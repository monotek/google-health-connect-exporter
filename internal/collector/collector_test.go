package collector_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/monotek/google-health-connect-exporter/internal/collector"
	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

var berlin = time.FixedZone("CET", 3600)

// now is 26.12.2026 14:30 local time.
var now = time.Date(2026, 12, 26, 14, 30, 0, 0, berlin)

// at is 26.12.2026 08:00 UTC, Unix 1798272000.
var at = time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)

type fakeSource struct {
	mu     sync.Mutex
	newest map[healthapi.DataType]healthapi.DataPoint
	all    map[healthapi.DataType][]healthapi.DataPoint
	errs   map[healthapi.DataType]error
	since  map[healthapi.DataType]time.Time
	calls  map[healthapi.DataType]int
}

func newFake() *fakeSource {
	return &fakeSource{
		newest: map[healthapi.DataType]healthapi.DataPoint{},
		all:    map[healthapi.DataType][]healthapi.DataPoint{},
		errs:   map[healthapi.DataType]error{},
		since:  map[healthapi.DataType]time.Time{},
		calls:  map[healthapi.DataType]int{},
	}
}

func (f *fakeSource) record(dt healthapi.DataType, since time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.since[dt] = since
	f.calls[dt]++
	return f.errs[dt]
}

func (f *fakeSource) Newest(_ context.Context, dt healthapi.DataType, since time.Time) (healthapi.DataPoint, bool, error) {
	if err := f.record(dt, since); err != nil {
		return healthapi.DataPoint{}, false, err
	}
	p, ok := f.newest[dt]
	return p, ok, nil
}

func (f *fakeSource) All(_ context.Context, dt healthapi.DataType, since time.Time) ([]healthapi.DataPoint, error) {
	if err := f.record(dt, since); err != nil {
		return nil, err
	}
	return f.all[dt], nil
}

func options(types ...healthapi.DataType) collector.Options {
	return collector.Options{
		Lookback:       24 * time.Hour,
		SparseLookback: 30 * 24 * time.Hour,
		DataTypes:      types,
		Now:            func() time.Time { return now },
	}
}

// polled returns a collector for the data types that has polled src once.
func polled(t *testing.T, src collector.Source, types ...healthapi.DataType) *collector.Collector {
	t.Helper()
	c, err := collector.New(src, options(types...))
	if err != nil {
		t.Fatal(err)
	}
	c.Poll(context.Background())
	return c
}

// values gathers c and returns each series as `name{label="value"}` → value.
func values(t *testing.T, c prometheus.Collector) map[string]float64 {
	t.Helper()
	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(c)
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, mf := range mfs {
		for _, m := range mf.GetMetric() {
			var labels []string
			for _, l := range m.GetLabel() {
				labels = append(labels, fmt.Sprintf("%s=%q", l.GetName(), l.GetValue()))
			}
			sort.Strings(labels)
			key := mf.GetName()
			if len(labels) > 0 {
				key += "{" + strings.Join(labels, ",") + "}"
			}
			out[key] = m.GetGauge().GetValue()
		}
	}
	return out
}

// signalValues drops the poll bookkeeping metrics from values.
func signalValues(t *testing.T, c prometheus.Collector) map[string]float64 {
	got := values(t, c)
	maps.DeleteFunc(got, func(k string, _ float64) bool {
		return strings.HasPrefix(k, "google_health_query_success") || k == "google_health_last_poll_timestamp_seconds"
	})
	return got
}

func f64(v float64) *float64       { return &v }
func i64(v int64) *healthapi.Int64 { n := healthapi.Int64(v); return &n }

func span(start, end string) healthapi.Timing {
	s, _ := time.Parse(time.RFC3339, start)
	e, _ := time.Parse(time.RFC3339, end)
	return healthapi.Timing{Interval: &healthapi.Interval{StartTime: s, EndTime: e}}
}

const ts = `google_health_last_sample_timestamp_seconds{data_type=%q}`

func sampleTS(dt string) string { return fmt.Sprintf(ts, dt) }

// Worked examples: what each data type's newest point or today's points
// turn into.
func TestSignals(t *testing.T) {
	tests := []struct {
		dt     healthapi.DataType
		newest *healthapi.DataPoint
		all    []healthapi.DataPoint
		want   map[string]float64
	}{
		{dt: "heart-rate", newest: &healthapi.DataPoint{Time: at, HeartRate: &healthapi.HeartRate{BeatsPerMinute: 72}},
			want: map[string]float64{"google_health_heart_rate_bpm": 72, sampleTS("heart-rate"): 1798272000}},
		{dt: "heart-rate-variability", newest: &healthapi.DataPoint{Time: at, HeartRateVariability: &healthapi.HeartRateVariability{RMSSDMilliseconds: f64(44.2)}},
			want: map[string]float64{"google_health_hrv_rmssd_milliseconds": 44.2, sampleTS("heart-rate-variability"): 1798272000}},
		{dt: "heart-rate-variability", newest: &healthapi.DataPoint{Time: at, HeartRateVariability: &healthapi.HeartRateVariability{}},
			want: map[string]float64{}}, // SDNN-only point: no RMSSD to report
		{dt: "oxygen-saturation", newest: &healthapi.DataPoint{Time: at, OxygenSaturation: &healthapi.OxygenSaturation{Percentage: 96.5}},
			want: map[string]float64{"google_health_oxygen_saturation_ratio": 0.965, sampleTS("oxygen-saturation"): 1798272000}},
		{dt: "respiratory-rate-sleep-summary", newest: &healthapi.DataPoint{Time: at, RespiratoryRateSleepSummary: &healthapi.RespiratoryRateSleepSummary{FullSleepStats: &healthapi.RespiratoryRateStats{BreathsPerMinute: 14.5}}},
			want: map[string]float64{"google_health_sleep_respiratory_rate_breaths_per_minute": 14.5, sampleTS("respiratory-rate-sleep-summary"): 1798272000}},
		{dt: "skin-temperature-sensors", newest: &healthapi.DataPoint{Time: at, SkinTemperatureSensors: &healthapi.SkinTemperatureSensors{SensorData: []healthapi.SkinTemperatureReading{
			{TemperatureCelsius: 38.5, Metadata: &healthapi.SensorMetadata{SensorType: "INTERNAL_DEVICE_TEMPERATURE_SENSOR"}},
			{TemperatureCelsius: 33.1, Metadata: &healthapi.SensorMetadata{SensorType: "SKIN_TEMPERATURE_SENSOR"}}}}},
			want: map[string]float64{"google_health_skin_temperature_celsius": 33.1, sampleTS("skin-temperature-sensors"): 1798272000}},
		{dt: "skin-temperature-sensors", newest: &healthapi.DataPoint{Time: at, SkinTemperatureSensors: &healthapi.SkinTemperatureSensors{SensorData: []healthapi.SkinTemperatureReading{
			{TemperatureCelsius: 38.5, Metadata: &healthapi.SensorMetadata{SensorType: "INTERNAL_DEVICE_TEMPERATURE_SENSOR"}}}}},
			want: map[string]float64{}}, // only the device's own temperature: not skin
		{dt: "skin-temperature-sensors", newest: &healthapi.DataPoint{Time: at, SkinTemperatureSensors: &healthapi.SkinTemperatureSensors{SensorData: []healthapi.SkinTemperatureReading{
			{TemperatureCelsius: 32.4}}}},
			want: map[string]float64{"google_health_skin_temperature_celsius": 32.4, sampleTS("skin-temperature-sensors"): 1798272000}}, // no sensor type: assume skin
		{dt: "daily-resting-heart-rate", newest: &healthapi.DataPoint{Time: at, DailyRestingHeartRate: &healthapi.DailyRestingHeartRate{BeatsPerMinute: 58}},
			want: map[string]float64{"google_health_resting_heart_rate_bpm": 58, sampleTS("daily-resting-heart-rate"): 1798272000}},
		{dt: "daily-heart-rate-variability", newest: &healthapi.DataPoint{Time: at, DailyHeartRateVariability: &healthapi.DailyHeartRateVariability{
			AverageMilliseconds: f64(41.5), DeepSleepRMSSDMilliseconds: f64(48), NonRemHeartRateBeatsPerMinute: i64(55), Entropy: f64(2.1)}},
			want: map[string]float64{
				"google_health_daily_hrv_milliseconds":                  41.5,
				"google_health_daily_hrv_deep_sleep_rmssd_milliseconds": 48,
				"google_health_daily_non_rem_heart_rate_bpm":            55,
				"google_health_daily_hrv_entropy":                       2.1,
				sampleTS("daily-heart-rate-variability"):                1798272000,
			}},
		{dt: "daily-heart-rate-variability", newest: &healthapi.DataPoint{Time: at, DailyHeartRateVariability: &healthapi.DailyHeartRateVariability{AverageMilliseconds: f64(41.5)}},
			want: map[string]float64{"google_health_daily_hrv_milliseconds": 41.5, sampleTS("daily-heart-rate-variability"): 1798272000}},
		{dt: "daily-heart-rate-zones", newest: &healthapi.DataPoint{Time: at, DailyHeartRateZones: &healthapi.DailyHeartRateZones{HeartRateZones: []healthapi.HeartRateZone{
			{Type: "MODERATE", MinBeatsPerMinute: 120, MaxBeatsPerMinute: 140}, {Type: "PEAK", MinBeatsPerMinute: 165, MaxBeatsPerMinute: 220}}}},
			want: map[string]float64{
				`google_health_heart_rate_zone_min_bpm{zone="moderate"}`: 120,
				`google_health_heart_rate_zone_max_bpm{zone="moderate"}`: 140,
				`google_health_heart_rate_zone_min_bpm{zone="peak"}`:     165,
				`google_health_heart_rate_zone_max_bpm{zone="peak"}`:     220,
				sampleTS("daily-heart-rate-zones"):                       1798272000,
			}},
		{dt: "daily-oxygen-saturation", newest: &healthapi.DataPoint{Time: at, DailyOxygenSaturation: &healthapi.DailyOxygenSaturation{AveragePercentage: 95, LowerBoundPercentage: 91, UpperBoundPercentage: 99}},
			want: map[string]float64{
				`google_health_daily_oxygen_saturation_ratio{stat="average"}`:     0.95,
				`google_health_daily_oxygen_saturation_ratio{stat="lower_bound"}`: 0.91,
				`google_health_daily_oxygen_saturation_ratio{stat="upper_bound"}`: 0.99,
				sampleTS("daily-oxygen-saturation"):                               1798272000,
			}},
		{dt: "daily-respiratory-rate", newest: &healthapi.DataPoint{Time: at, DailyRespiratoryRate: &healthapi.DailyRespiratoryRate{BreathsPerMinute: 15.2}},
			want: map[string]float64{"google_health_daily_respiratory_rate_breaths_per_minute": 15.2, sampleTS("daily-respiratory-rate"): 1798272000}},
		{dt: "daily-sleep-temperature-derivations", newest: &healthapi.DataPoint{Time: at, DailySleepTemperatureDerivations: &healthapi.DailySleepTemperatureDerivations{NightlyTemperatureCelsius: 34.2, BaselineTemperatureCelsius: f64(33.9)}},
			want: map[string]float64{
				`google_health_sleep_temperature_celsius{stat="nightly"}`:  34.2,
				`google_health_sleep_temperature_celsius{stat="baseline"}`: 33.9,
				sampleTS("daily-sleep-temperature-derivations"):            1798272000,
			}},
		{dt: "sleep", newest: &healthapi.DataPoint{Time: at, Sleep: &healthapi.Sleep{Summary: healthapi.SleepSummary{
			MinutesAsleep: 402, MinutesAwake: 48, MinutesInSleepPeriod: 450, MinutesToFallAsleep: 12,
			StagesSummary: []healthapi.SleepStageSummary{{Type: "DEEP", Minutes: 71}, {Type: "REM", Minutes: 95}}}}},
			want: map[string]float64{
				"google_health_sleep_asleep_seconds":              24120,
				"google_health_sleep_awake_seconds":               2880,
				"google_health_sleep_period_seconds":              27000,
				"google_health_sleep_latency_seconds":             720,
				`google_health_sleep_stage_seconds{stage="deep"}`: 4260,
				`google_health_sleep_stage_seconds{stage="rem"}`:  5700,
				sampleTS("sleep"):                                 1798272000,
			}},
		{dt: "weight", newest: &healthapi.DataPoint{Time: at, Weight: &healthapi.Weight{WeightGrams: 81250}},
			want: map[string]float64{"google_health_weight_grams": 81250, sampleTS("weight"): 1798272000}},
		{dt: "body-fat", newest: &healthapi.DataPoint{Time: at, BodyFat: &healthapi.BodyFat{Percentage: 18.5}},
			want: map[string]float64{"google_health_body_fat_ratio": 0.185, sampleTS("body-fat"): 1798272000}},
		{dt: "height", newest: &healthapi.DataPoint{Time: at, Height: &healthapi.Height{HeightMillimeters: 1825}},
			want: map[string]float64{"google_health_height_meters": 1.825, sampleTS("height"): 1798272000}},
		{dt: "blood-glucose", newest: &healthapi.DataPoint{Time: at, BloodGlucose: &healthapi.BloodGlucose{MilligramsPerDeciliter: 94}},
			want: map[string]float64{"google_health_blood_glucose_mg_per_dl": 94, sampleTS("blood-glucose"): 1798272000}},
		{dt: "core-body-temperature", newest: &healthapi.DataPoint{Time: at, CoreBodyTemperature: &healthapi.CoreBodyTemperature{TemperatureCelsius: 36.8}},
			want: map[string]float64{"google_health_body_temperature_celsius": 36.8, sampleTS("core-body-temperature"): 1798272000}},
		{dt: "vo2-max", newest: &healthapi.DataPoint{Time: at, VO2Max: &healthapi.VO2Max{VO2Max: 48.5}},
			want: map[string]float64{"google_health_vo2_max_ml_per_kg_min": 48.5, sampleTS("vo2-max"): 1798272000}},
		{dt: "daily-vo2-max", newest: &healthapi.DataPoint{Time: at, DailyVO2Max: &healthapi.DailyVO2Max{VO2Max: 47}},
			want: map[string]float64{"google_health_daily_vo2_max_ml_per_kg_min": 47, sampleTS("daily-vo2-max"): 1798272000}},
		{dt: "run-vo2-max", newest: &healthapi.DataPoint{Time: at, RunVO2Max: &healthapi.RunVO2Max{RunVO2Max: 50.1}},
			want: map[string]float64{"google_health_run_vo2_max_ml_per_kg_min": 50.1, sampleTS("run-vo2-max"): 1798272000}},
		{dt: "speed", newest: &healthapi.DataPoint{Time: at, Speed: &healthapi.Speed{MillimetersPerSecond: 3100}},
			want: map[string]float64{"google_health_speed_meters_per_second": 3.1, sampleTS("speed"): 1798272000}},
		{dt: "step-cadence", newest: &healthapi.DataPoint{Time: at, StepCadence: &healthapi.StepCadence{StepsPerMinute: 168}},
			want: map[string]float64{"google_health_step_cadence_steps_per_minute": 168, sampleTS("step-cadence"): 1798272000}},
		{dt: "stride-length", newest: &healthapi.DataPoint{Time: at, StrideLength: &healthapi.StrideLength{Millimeters: 1100}},
			want: map[string]float64{"google_health_stride_length_meters": 1.1, sampleTS("stride-length"): 1798272000}},
		{dt: "running-vertical-oscillation", newest: &healthapi.DataPoint{Time: at, RunningVerticalOscillation: &healthapi.RunningVerticalOscillation{Millimeters: 85}},
			want: map[string]float64{"google_health_running_vertical_oscillation_meters": 0.085, sampleTS("running-vertical-oscillation"): 1798272000}},
		{dt: "exercise", newest: &healthapi.DataPoint{Time: at, Exercise: &healthapi.Exercise{ExerciseType: "RUNNING", DisplayName: "Run", ActiveDuration: "2400s",
			MetricsSummary: healthapi.ExerciseSummary{CaloriesKcal: f64(410.5), DistanceMillimeters: f64(7200000), Steps: i64(6900), AverageHeartRateBeatsPerMinute: i64(151)}}},
			want: map[string]float64{
				"google_health_exercise_active_seconds":                           2400,
				"google_health_exercise_energy_kilocalories":                      410.5,
				"google_health_exercise_distance_meters":                          7200,
				"google_health_exercise_steps":                                    6900,
				"google_health_exercise_heart_rate_bpm":                           151,
				`google_health_exercise_info{exercise_type="running",name="Run"}`: 1,
				sampleTS("exercise"):                                              1798272000,
			}},
		{dt: "mindfulness-session", newest: &healthapi.DataPoint{Time: at, MindfulnessSession: &healthapi.MindfulnessSession{
			Timing: span("2026-12-26T07:50:00Z", "2026-12-26T08:00:00Z"), HeartRateSummary: &healthapi.HeartRateSummary{AverageBeatsPerMinute: 61}}},
			want: map[string]float64{"google_health_mindfulness_session_seconds": 600, "google_health_mindfulness_heart_rate_bpm": 61, sampleTS("mindfulness-session"): 1798272000}},
		{dt: "electrocardiogram", newest: &healthapi.DataPoint{Time: at, Electrocardiogram: &healthapi.Electrocardiogram{ResultClassification: "NORMAL_SINUS_RHYTHM", BeatsPerMinuteAvg: i64(64)}},
			want: map[string]float64{
				"google_health_ecg_heart_rate_bpm":                             64,
				`google_health_ecg_info{classification="normal_sinus_rhythm"}`: 1,
				sampleTS("electrocardiogram"):                                  1798272000,
			}},
		{dt: "heart-rate-notification", all: []healthapi.DataPoint{
			{Time: at, HeartRateNotification: &healthapi.HeartRateNotification{NotificationType: "HIGH"}},
			{Time: at.Add(-time.Hour), HeartRateNotification: &healthapi.HeartRateNotification{NotificationType: "HIGH"}}},
			want: map[string]float64{
				`google_health_heart_rate_notifications{type="high"}`: 2,
				`google_health_heart_rate_notifications{type="low"}`:  0,
				sampleTS("heart-rate-notification"):                   1798272000,
			}},
		{dt: "irregular-rhythm-notification", all: []healthapi.DataPoint{
			{Time: at.Add(-48 * time.Hour), IrregularRhythmNotification: &healthapi.IrregularRhythmNotification{}},
			{Time: at, IrregularRhythmNotification: &healthapi.IrregularRhythmNotification{}}},
			want: map[string]float64{"google_health_irregular_rhythm_notifications": 2, sampleTS("irregular-rhythm-notification"): 1798272000}},
		{dt: "irregular-rhythm-notification", all: nil,
			want: map[string]float64{"google_health_irregular_rhythm_notifications": 0}},
		{dt: "steps", all: []healthapi.DataPoint{{Steps: &healthapi.Steps{Count: 60}}, {Steps: &healthapi.Steps{Count: 40}}},
			want: map[string]float64{"google_health_steps_today": 100}},
		{dt: "distance", all: []healthapi.DataPoint{{Distance: &healthapi.Distance{Millimeters: 1500000}}, {Distance: &healthapi.Distance{Millimeters: 250000}}},
			want: map[string]float64{"google_health_distance_today_meters": 1750}},
		{dt: "floors", all: []healthapi.DataPoint{{Floors: &healthapi.Floors{Count: 3}}, {Floors: &healthapi.Floors{Count: 2}}},
			want: map[string]float64{"google_health_floors_today": 5}},
		{dt: "altitude", all: []healthapi.DataPoint{{Altitude: &healthapi.Altitude{GainMillimeters: 12000}}, {Altitude: &healthapi.Altitude{GainMillimeters: -2000}}},
			want: map[string]float64{"google_health_altitude_gain_today_meters": 10}},
		{dt: "active-energy-burned", all: []healthapi.DataPoint{{ActiveEnergyBurned: &healthapi.ActiveEnergyBurned{Kcal: 120.5}}, {ActiveEnergyBurned: &healthapi.ActiveEnergyBurned{Kcal: 80}}},
			want: map[string]float64{"google_health_active_energy_burned_today_kilocalories": 200.5}},
		{dt: "active-minutes", all: []healthapi.DataPoint{
			{ActiveMinutes: &healthapi.ActiveMinutes{ByActivityLevel: []healthapi.ActiveMinutesAtLevel{{ActivityLevel: "LIGHT", ActiveMinutes: 20}, {ActivityLevel: "VIGOROUS", ActiveMinutes: 5}}}},
			{ActiveMinutes: &healthapi.ActiveMinutes{ByActivityLevel: []healthapi.ActiveMinutesAtLevel{{ActivityLevel: "LIGHT", ActiveMinutes: 10}}}}},
			want: map[string]float64{
				`google_health_active_time_today_seconds{level="light"}`:    1800,
				`google_health_active_time_today_seconds{level="moderate"}`: 0,
				`google_health_active_time_today_seconds{level="vigorous"}`: 300,
			}},
		{dt: "active-zone-minutes", all: []healthapi.DataPoint{
			{ActiveZoneMinutes: &healthapi.ActiveZoneMinutes{HeartRateZone: "FAT_BURN", ActiveZoneMinutes: 1}},
			{ActiveZoneMinutes: &healthapi.ActiveZoneMinutes{HeartRateZone: "CARDIO", ActiveZoneMinutes: 2}},
			{ActiveZoneMinutes: &healthapi.ActiveZoneMinutes{HeartRateZone: "CARDIO", ActiveZoneMinutes: 2}}},
			want: map[string]float64{
				`google_health_active_zone_minutes_today{zone="fat_burn"}`: 1,
				`google_health_active_zone_minutes_today{zone="cardio"}`:   4,
				`google_health_active_zone_minutes_today{zone="peak"}`:     0,
			}},
		{dt: "activity-level", all: []healthapi.DataPoint{
			{ActivityLevel: &healthapi.ActivityLevel{Timing: span("2026-12-26T06:00:00Z", "2026-12-26T06:30:00Z"), Type: "SEDENTARY"}},
			{ActivityLevel: &healthapi.ActivityLevel{Timing: span("2026-12-26T06:30:00Z", "2026-12-26T06:40:00Z"), Type: "VERY_ACTIVE"}}},
			want: map[string]float64{
				`google_health_activity_level_today_seconds{level="sedentary"}`:         1800,
				`google_health_activity_level_today_seconds{level="lightly_active"}`:    0,
				`google_health_activity_level_today_seconds{level="moderately_active"}`: 0,
				`google_health_activity_level_today_seconds{level="very_active"}`:       600,
			}},
		{dt: "sedentary-period", all: []healthapi.DataPoint{
			{SedentaryPeriod: &healthapi.SedentaryPeriod{Timing: span("2026-12-26T06:00:00Z", "2026-12-26T07:00:00Z")}},
			{SedentaryPeriod: &healthapi.SedentaryPeriod{Timing: span("2026-12-26T09:00:00Z", "2026-12-26T09:15:00Z")}},
			// Local midnight is 25.12. 23:00 UTC: 10 of these 20 minutes are today.
			{SedentaryPeriod: &healthapi.SedentaryPeriod{Timing: span("2026-12-25T22:50:00Z", "2026-12-25T23:10:00Z")}},
			// Yesterday only.
			{SedentaryPeriod: &healthapi.SedentaryPeriod{Timing: span("2026-12-25T20:00:00Z", "2026-12-25T21:00:00Z")}}},
			want: map[string]float64{"google_health_sedentary_today_seconds": 5100}},
		{dt: "time-in-heart-rate-zone", all: []healthapi.DataPoint{
			{TimeInHeartRateZone: &healthapi.TimeInHeartRateZone{Timing: span("2026-12-26T07:00:00Z", "2026-12-26T07:20:00Z"), Type: "MODERATE"}},
			{TimeInHeartRateZone: &healthapi.TimeInHeartRateZone{Timing: span("2026-12-26T07:20:00Z", "2026-12-26T07:25:00Z"), Type: "PEAK"}}},
			want: map[string]float64{
				`google_health_heart_rate_zone_today_seconds{zone="light"}`:    0,
				`google_health_heart_rate_zone_today_seconds{zone="moderate"}`: 1200,
				`google_health_heart_rate_zone_today_seconds{zone="vigorous"}`: 0,
				`google_health_heart_rate_zone_today_seconds{zone="peak"}`:     300,
			}},
		{dt: "swim-lengths-data", all: []healthapi.DataPoint{
			{SwimLengthsData: &healthapi.SwimLengthsData{SwimStrokeType: "FREESTYLE", StrokeCount: 18}},
			{SwimLengthsData: &healthapi.SwimLengthsData{SwimStrokeType: "FREESTYLE", StrokeCount: 20}}},
			want: map[string]float64{"google_health_swim_lengths_today": 2, "google_health_swim_strokes_today": 38}},
		{dt: "hydration-log", all: []healthapi.DataPoint{
			{HydrationLog: &healthapi.HydrationLog{AmountConsumed: healthapi.Volume{Milliliters: 250}}},
			{HydrationLog: &healthapi.HydrationLog{AmountConsumed: healthapi.Volume{Milliliters: 500}}}},
			want: map[string]float64{"google_health_hydration_today_liters": 0.75}},
		{dt: "nutrition-log", all: []healthapi.DataPoint{
			{NutritionLog: &healthapi.NutritionLog{Energy: &healthapi.Energy{Kcal: 520}, TotalCarbohydrate: &healthapi.Grams{Grams: 60}, TotalFat: &healthapi.Grams{Grams: 18},
				Nutrients: []healthapi.Nutrient{{Nutrient: "PROTEIN", Quantity: healthapi.Grams{Grams: 25}}, {Nutrient: "SUGAR", Quantity: healthapi.Grams{Grams: 12}}}}},
			{NutritionLog: &healthapi.NutritionLog{Energy: &healthapi.Energy{Kcal: 80}}}},
			want: map[string]float64{
				"google_health_nutrition_today_kilocalories":                   600,
				`google_health_nutrition_today_grams{nutrient="carbohydrate"}`: 60,
				`google_health_nutrition_today_grams{nutrient="fat"}`:          18,
				`google_health_nutrition_today_grams{nutrient="protein"}`:      25,
			}},
	}
	covered := map[healthapi.DataType]bool{}
	for _, tt := range tests {
		covered[tt.dt] = true
	}
	for _, dt := range collector.DataTypes() {
		if !covered[dt] {
			t.Errorf("%s has no worked example", dt)
		}
	}
	for _, tt := range tests {
		t.Run(string(tt.dt), func(t *testing.T) {
			src := newFake()
			if tt.newest != nil {
				src.newest[tt.dt] = *tt.newest
			}
			src.all[tt.dt] = tt.all
			got := signalValues(t, polled(t, src, tt.dt))
			for k, want := range tt.want {
				if v, ok := got[k]; !ok || !near(v, want) {
					t.Errorf("%s = %v (present %v), want %v", k, v, ok, want)
				}
			}
			for k := range got {
				if _, ok := tt.want[k]; !ok {
					t.Errorf("unexpected series %s = %v", k, got[k])
				}
			}
		})
	}
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

// The client knows every data type the collector supports.
func TestEverySupportedDataTypeIsKnownToTheClient(t *testing.T) {
	for _, dt := range collector.DataTypes() {
		if _, err := healthapi.Scopes([]healthapi.DataType{dt}); err != nil {
			t.Errorf("collector supports %q, which the client doesn't know: %v", dt, err)
		}
	}
	if n := len(collector.DataTypes()); n < 40 {
		t.Errorf("collector supports %d data types, want all readable ones (40+)", n)
	}
}

func TestCollectorQueriesEachTypeOverItsWindow(t *testing.T) {
	src := newFake()
	polled(t, src, "heart-rate", "weight", "steps", "nutrition-log", "irregular-rhythm-notification")

	midnight := time.Date(2026, 12, 26, 0, 0, 0, 0, berlin)
	polled(t, src, "sedentary-period")
	// Duration totals look back a day before midnight for intervals that
	// started yesterday, and clip them to today.
	if got, want := src.since["sedentary-period"], midnight.Add(-24*time.Hour); !got.Equal(want) {
		t.Errorf("sedentary-period since = %v, want %v", got, want)
	}
	for dt, want := range map[healthapi.DataType]time.Time{
		"heart-rate":                    now.Add(-24 * time.Hour),
		"weight":                        now.Add(-30 * 24 * time.Hour),
		"irregular-rhythm-notification": now.Add(-30 * 24 * time.Hour),
		"steps":                         midnight,
		"nutrition-log":                 midnight,
	} {
		if got := src.since[dt]; !got.Equal(want) {
			t.Errorf("%s since = %v, want %v", dt, got, want)
		}
	}
}

func TestCollectorPollsOnlyConfiguredDataTypes(t *testing.T) {
	src := newFake()
	polled(t, src, "heart-rate")
	if got := slices.Collect(maps.Keys(src.calls)); !slices.Equal(got, []healthapi.DataType{"heart-rate"}) {
		t.Errorf("polled %v, want only heart-rate", got)
	}
}

func TestCollectorPollsAllDataTypesByDefault(t *testing.T) {
	src := newFake()
	polled(t, src)
	if len(src.calls) != len(collector.DataTypes()) {
		t.Errorf("polled %d data types, want all %d", len(src.calls), len(collector.DataTypes()))
	}
}

func TestDuplicateDataTypesAndLabelsStillScrape(t *testing.T) {
	src := newFake()
	src.all["steps"] = []healthapi.DataPoint{{Steps: &healthapi.Steps{Count: 5}}}
	src.newest["sleep"] = healthapi.DataPoint{Time: at, Sleep: &healthapi.Sleep{Summary: healthapi.SleepSummary{
		StagesSummary: []healthapi.SleepStageSummary{{Type: "DEEP", Minutes: 30}, {Type: "DEEP", Minutes: 20}}}}}
	src.newest["daily-heart-rate-zones"] = healthapi.DataPoint{Time: at, DailyHeartRateZones: &healthapi.DailyHeartRateZones{
		HeartRateZones: []healthapi.HeartRateZone{{Type: "PEAK", MinBeatsPerMinute: 160}, {Type: "PEAK", MinBeatsPerMinute: 165}}}}

	got := values(t, polled(t, src, "steps", "steps", "sleep", "daily-heart-rate-zones")) // fails on duplicate series
	if got["google_health_steps_today"] != 5 {
		t.Errorf("steps = %v, want 5", got["google_health_steps_today"])
	}
	if v := got[`google_health_sleep_stage_seconds{stage="deep"}`]; v != 3000 {
		t.Errorf("deep sleep = %v, want both entries summed (3000)", v)
	}
}

// A data point the collector can't handle (here: no member for its data
// type) fails that data type instead of crashing the exporter.
func TestUnexpectedDataPointFailsOnlyItsDataType(t *testing.T) {
	src := newFake()
	src.newest["heart-rate"] = healthapi.DataPoint{Time: at}
	src.all["steps"] = []healthapi.DataPoint{{Steps: &healthapi.Steps{Count: 5}}}

	got := values(t, polled(t, src, "heart-rate", "steps"))
	if got[`google_health_query_success{data_type="heart-rate"}`] != 0 {
		t.Error("want heart-rate query_success 0")
	}
	if got["google_health_steps_today"] != 5 {
		t.Error("want steps unaffected")
	}
}

func TestNewRejectsUnsupportedDataType(t *testing.T) {
	if _, err := collector.New(newFake(), options("blood-pressure")); err == nil {
		t.Error("want error for an unsupported data type")
	}
}

func TestCollectorReportsFailedDataTypeAndKeepsOthers(t *testing.T) {
	src := newFake()
	src.newest["heart-rate"] = healthapi.DataPoint{Time: at, HeartRate: &healthapi.HeartRate{BeatsPerMinute: 72}}
	src.errs["daily-resting-heart-rate"] = errors.New("HTTP 403")
	src.errs["steps"] = errors.New("HTTP 429")

	got := values(t, polled(t, src, "heart-rate", "daily-resting-heart-rate", "steps"))
	want := map[string]float64{
		"google_health_heart_rate_bpm":                                      72,
		`google_health_query_success{data_type="heart-rate"}`:               1,
		`google_health_query_success{data_type="daily-resting-heart-rate"}`: 0,
		`google_health_query_success{data_type="steps"}`:                    0,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if _, ok := got["google_health_steps_today"]; ok {
		t.Error("failed steps query still exposes google_health_steps_today")
	}
	if got["google_health_last_poll_timestamp_seconds"] != 1798291800 {
		t.Errorf("last poll = %v, want 1798291800", got["google_health_last_poll_timestamp_seconds"])
	}
}

func TestScrapeServesLastPollWithoutQueryingAPI(t *testing.T) {
	src := newFake()
	src.newest["heart-rate"] = healthapi.DataPoint{Time: at, HeartRate: &healthapi.HeartRate{BeatsPerMinute: 72}}
	c := polled(t, src, "heart-rate")

	testutil.CollectAndCount(c)
	testutil.CollectAndCount(c)
	if src.calls["heart-rate"] != 1 {
		t.Errorf("API queried %d times for one poll and two scrapes, want 1", src.calls["heart-rate"])
	}
}

func TestScrapeBeforeFirstPollExposesNothing(t *testing.T) {
	src := newFake()
	c, err := collector.New(src, options("heart-rate"))
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.CollectAndCount(c); got != 0 {
		t.Errorf("got %d metrics before the first poll, want 0", got)
	}
	if len(src.calls) != 0 {
		t.Error("scrape queried the API")
	}
}

func TestRunPollsImmediatelyAndStopsWithContext(t *testing.T) {
	src := newFake()
	src.newest["heart-rate"] = healthapi.DataPoint{Time: at, HeartRate: &healthapi.HeartRate{BeatsPerMinute: 72}}
	c, err := collector.New(src, options("heart-rate"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx, time.Hour); close(done) }()

	deadline := time.Now().Add(2 * time.Second)
	for testutil.CollectAndCount(c, "google_health_heart_rate_bpm") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("Run did not poll at start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

// blockingSource holds every call until release is closed or the call's
// context ends, and records how many calls were in flight at once.
type blockingSource struct {
	release chan struct{}

	mu       sync.Mutex
	inFlight int
	peak     int
	calls    int
}

func (b *blockingSource) block(ctx context.Context) error {
	b.mu.Lock()
	b.inFlight++
	b.calls++
	b.peak = max(b.peak, b.inFlight)
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.inFlight--
		b.mu.Unlock()
	}()
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *blockingSource) Newest(ctx context.Context, _ healthapi.DataType, _ time.Time) (healthapi.DataPoint, bool, error) {
	return healthapi.DataPoint{}, false, b.block(ctx)
}

func (b *blockingSource) All(ctx context.Context, _ healthapi.DataType, _ time.Time) ([]healthapi.DataPoint, error) {
	return nil, b.block(ctx)
}

// waitInFlight waits until n calls are in flight.
func (b *blockingSource) waitInFlight(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		b.mu.Lock()
		got := b.inFlight
		b.mu.Unlock()
		if got >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d calls in flight, want %d", got, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// callLimit mirrors the collector's limit on API calls in flight.
const callLimit = 8

// startPoll starts one poll over all data types. When the test ends, the
// poll is cancelled, so a failed test doesn't leave it blocked.
func startPoll(t *testing.T, ctx context.Context, src collector.Source) (*collector.Collector, chan struct{}) {
	t.Helper()
	if n := len(collector.DataTypes()); n <= callLimit {
		t.Fatalf("only %d data types: the limit of %d is never reached", n, callLimit)
	}
	ctx, cancel := context.WithCancel(ctx)
	t.Cleanup(cancel)
	c, err := collector.New(src, options())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { c.Poll(ctx); close(done) }()
	return c, done
}

func waitDone(t *testing.T, done chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}

func TestPollRunsAtMostCallLimitCallsAtOnce(t *testing.T) {
	src := &blockingSource{release: make(chan struct{})}
	_, done := startPoll(t, context.Background(), src)

	src.waitInFlight(t, callLimit)
	time.Sleep(50 * time.Millisecond) // room for one call too many to start
	close(src.release)
	waitDone(t, done, "Poll did not return after release")

	if src.peak != callLimit {
		t.Errorf("peak in-flight calls = %d, want %d", src.peak, callLimit)
	}
	if src.calls != len(collector.DataTypes()) {
		t.Errorf("%d calls, want one per data type (%d)", src.calls, len(collector.DataTypes()))
	}
}

func TestPollEndsWhenCancelledWithCallsQueued(t *testing.T) {
	src := &blockingSource{release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	c, done := startPoll(t, ctx, src)

	src.waitInFlight(t, callLimit)
	cancel()
	waitDone(t, done, "Poll did not return after cancel")

	got := values(t, c)
	for _, dt := range collector.DataTypes() {
		key := fmt.Sprintf(`google_health_query_success{data_type="%s"}`, dt)
		if v, ok := got[key]; !ok || v != 0 {
			t.Errorf("%s = %v (present %v), want 0", key, v, ok)
		}
	}
}
