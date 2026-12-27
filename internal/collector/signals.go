package collector

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/monotek/google-health-connect-exporter/internal/healthapi"
)

// window is the time range a data type is read over.
type window int

const (
	recent window = iota // the last Lookback: readings taken all the time
	sparse               // the last SparseLookback: readings taken now and then
	today                // since local midnight: daily totals
)

// signal says how a data type turns into metrics: from its newest point in
// the window, or from all points in the window (totals and counts).
type signal struct {
	window window
	newest func(healthapi.DataPoint) []value
	all    func(pts []healthapi.DataPoint, from time.Time) []value
	stamp  bool // for all: also expose the newest point's time
	// spans: all sums interval durations. Intervals may start before the
	// window (e.g. 23:50 to 00:10), so they are read from a day earlier and
	// clipped to from, the window's start.
	spans bool
}

type value struct {
	desc   *prometheus.Desc
	v      float64
	labels []string
}

// descs collects every metric description for Describe.
var descs []*prometheus.Desc

func gauge(name, help string, labels ...string) *prometheus.Desc {
	d := prometheus.NewDesc("google_health_"+name, help, labels, nil)
	descs = append(descs, d)
	return d
}

func one(d *prometheus.Desc, v float64, labels ...string) []value {
	return []value{{desc: d, v: v, labels: labels}}
}

// opt returns d's value scaled by f, or nothing when the field is unset.
func opt[T float64 | healthapi.Int64](d *prometheus.Desc, p *T, f float64) []value {
	if p == nil {
		return nil
	}
	return one(d, float64(*p)*f)
}

// label turns an API enum into a label value: "FAT_BURN" -> "fat_burn".
func label(enum string) string { return strings.ToLower(enum) }

// perLabel returns one value per label, starting from zero for each of the
// known labels so that absent ones read 0 instead of vanishing.
func perLabel(d *prometheus.Desc, known []string, sums map[string]float64) []value {
	var out []value
	for _, l := range known {
		out = append(out, value{desc: d, v: sums[l], labels: []string{l}})
		delete(sums, l)
	}
	for _, l := range slices.Sorted(maps.Keys(sums)) { // labels not in known
		out = append(out, value{desc: d, v: sums[l], labels: []string{l}})
	}
	return out
}

func sum(pts []healthapi.DataPoint, f func(healthapi.DataPoint) float64) float64 {
	var s float64
	for _, p := range pts {
		s += f(p)
	}
	return s
}

func minutesToSeconds(m healthapi.Int64) float64 { return float64(m) * 60 }

// secondsFrom returns the part of iv after from, in seconds.
func secondsFrom(iv *healthapi.Interval, from time.Time) float64 {
	if iv == nil {
		return 0
	}
	start := iv.StartTime
	if start.Before(from) {
		start = from
	}
	if !iv.EndTime.After(start) {
		return 0
	}
	return iv.EndTime.Sub(start).Seconds()
}

const (
	inLookback = " (newest in the lookback window)"
	inSparse   = " (newest in the sparse lookback window)"
	sinceToday = " since local midnight"
)

var (
	heartRate        = gauge("heart_rate_bpm", "Heart rate"+inLookback+".")
	hrv              = gauge("hrv_rmssd_milliseconds", "Heart rate variability (RMSSD)"+inLookback+".")
	spo2             = gauge("oxygen_saturation_ratio", "Blood oxygen saturation (SpO2), 0-1"+inLookback+".")
	sleepRespiratory = gauge("sleep_respiratory_rate_breaths_per_minute", "Breathing rate during the last sleep"+inLookback+".")
	skinTemp         = gauge("skin_temperature_celsius", "Skin temperature"+inLookback+".")
	resting          = gauge("resting_heart_rate_bpm", "Daily resting heart rate"+inLookback+".")
	dailyHRV         = gauge("daily_hrv_milliseconds", "Daily average heart rate variability"+inLookback+".")
	dailyDeepRMSSD   = gauge("daily_hrv_deep_sleep_rmssd_milliseconds", "Daily HRV (RMSSD) in deep sleep"+inLookback+".")
	dailyNonRemHR    = gauge("daily_non_rem_heart_rate_bpm", "Daily heart rate in non-REM sleep"+inLookback+".")
	dailyHRVEntropy  = gauge("daily_hrv_entropy", "Daily heart rate variability entropy"+inLookback+".")
	zoneMin          = gauge("heart_rate_zone_min_bpm", "Lower limit of each heart rate zone"+inLookback+".", "zone")
	zoneMax          = gauge("heart_rate_zone_max_bpm", "Upper limit of each heart rate zone"+inLookback+".", "zone")
	dailySpO2        = gauge("daily_oxygen_saturation_ratio", "Daily blood oxygen saturation (SpO2), 0-1"+inLookback+".", "stat")
	dailyRespiratory = gauge("daily_respiratory_rate_breaths_per_minute", "Daily breathing rate"+inLookback+".")
	sleepTemp        = gauge("sleep_temperature_celsius", "Skin temperature during sleep: the night's and the personal baseline"+inLookback+".", "stat")
	sleepAsleep      = gauge("sleep_asleep_seconds", "Time asleep in the last sleep"+inLookback+".")
	sleepAwake       = gauge("sleep_awake_seconds", "Time awake in the last sleep"+inLookback+".")
	sleepPeriod      = gauge("sleep_period_seconds", "Length of the last sleep period"+inLookback+".")
	sleepLatency     = gauge("sleep_latency_seconds", "Time to fall asleep in the last sleep"+inLookback+".")
	sleepStage       = gauge("sleep_stage_seconds", "Time in each sleep stage in the last sleep"+inLookback+".", "stage")

	weight          = gauge("weight_grams", "Body weight"+inSparse+".")
	bodyFat         = gauge("body_fat_ratio", "Body fat, 0-1"+inSparse+".")
	height          = gauge("height_meters", "Body height"+inSparse+".")
	bloodGlucose    = gauge("blood_glucose_mg_per_dl", "Blood glucose in mg/dL"+inSparse+".")
	bodyTemp        = gauge("body_temperature_celsius", "Body temperature"+inSparse+".")
	vo2Max          = gauge("vo2_max_ml_per_kg_min", "VO2 max estimate"+inSparse+".")
	dailyVO2Max     = gauge("daily_vo2_max_ml_per_kg_min", "Daily VO2 max estimate"+inSparse+".")
	runVO2Max       = gauge("run_vo2_max_ml_per_kg_min", "VO2 max estimate from runs"+inSparse+".")
	speed           = gauge("speed_meters_per_second", "Speed"+inSparse+".")
	cadence         = gauge("step_cadence_steps_per_minute", "Step cadence"+inSparse+".")
	stride          = gauge("stride_length_meters", "Stride length"+inSparse+".")
	verticalOsc     = gauge("running_vertical_oscillation_meters", "Vertical oscillation while running"+inSparse+".")
	exActive        = gauge("exercise_active_seconds", "Active time of the last workout"+inSparse+".")
	exEnergy        = gauge("exercise_energy_kilocalories", "Energy burned in the last workout"+inSparse+".")
	exDistance      = gauge("exercise_distance_meters", "Distance of the last workout"+inSparse+".")
	exSteps         = gauge("exercise_steps", "Steps in the last workout"+inSparse+".")
	exHeartRate     = gauge("exercise_heart_rate_bpm", "Average heart rate in the last workout"+inSparse+".")
	exInfo          = gauge("exercise_info", "Type and name of the last workout"+inSparse+"; always 1.", "exercise_type", "name")
	mindSeconds     = gauge("mindfulness_session_seconds", "Length of the last mindfulness session"+inSparse+".")
	mindHeartRate   = gauge("mindfulness_heart_rate_bpm", "Average heart rate in the last mindfulness session"+inSparse+".")
	ecgHeartRate    = gauge("ecg_heart_rate_bpm", "Average heart rate in the last ECG"+inSparse+".")
	ecgInfo         = gauge("ecg_info", "Result of the last ECG"+inSparse+"; always 1.", "classification")
	hrNotifications = gauge("heart_rate_notifications", "High and low heart rate notifications in the sparse lookback window.", "type")
	irnCount        = gauge("irregular_rhythm_notifications", "Irregular heart rhythm notifications in the sparse lookback window.")

	steps        = gauge("steps_today", "Steps"+sinceToday+".")
	distance     = gauge("distance_today_meters", "Distance"+sinceToday+".")
	floors       = gauge("floors_today", "Floors climbed"+sinceToday+".")
	altitude     = gauge("altitude_gain_today_meters", "Net elevation gain"+sinceToday+".")
	activeEnergy = gauge("active_energy_burned_today_kilocalories", "Active energy burned"+sinceToday+".")
	activeTime   = gauge("active_time_today_seconds", "Active time per activity level"+sinceToday+".", "level")
	azm          = gauge("active_zone_minutes_today", "Active zone minutes per heart rate zone"+sinceToday+"; a point score, cardio and peak minutes count double.", "zone")
	activityTime = gauge("activity_level_today_seconds", "Time per activity level"+sinceToday+".", "level")
	sedentary    = gauge("sedentary_today_seconds", "Sedentary time"+sinceToday+".")
	zoneTime     = gauge("heart_rate_zone_today_seconds", "Time per heart rate zone"+sinceToday+".", "zone")
	swimLengths  = gauge("swim_lengths_today", "Swim lengths"+sinceToday+".")
	swimStrokes  = gauge("swim_strokes_today", "Swim strokes"+sinceToday+".")
	hydration    = gauge("hydration_today_liters", "Logged drinks"+sinceToday+".")
	nutritionKc  = gauge("nutrition_today_kilocalories", "Logged food energy"+sinceToday+".")
	nutritionG   = gauge("nutrition_today_grams", "Logged carbohydrate, fat and protein"+sinceToday+".", "nutrient")
)

// signals lists every data type the exporter reads.
var signals = map[healthapi.DataType]signal{
	"heart-rate": {window: recent, newest: func(p healthapi.DataPoint) []value {
		return one(heartRate, float64(p.HeartRate.BeatsPerMinute))
	}},
	"heart-rate-variability": {window: recent, newest: func(p healthapi.DataPoint) []value {
		if p.HeartRateVariability.RMSSDMilliseconds == nil { // SDNN-only point
			return nil
		}
		return one(hrv, *p.HeartRateVariability.RMSSDMilliseconds)
	}},
	"oxygen-saturation": {window: recent, newest: func(p healthapi.DataPoint) []value {
		return one(spo2, p.OxygenSaturation.Percentage/100)
	}},
	"respiratory-rate-sleep-summary": {window: recent, newest: func(p healthapi.DataPoint) []value {
		if p.RespiratoryRateSleepSummary.FullSleepStats == nil {
			return nil
		}
		return one(sleepRespiratory, p.RespiratoryRateSleepSummary.FullSleepStats.BreathsPerMinute)
	}},
	"skin-temperature-sensors": {window: recent, newest: func(p healthapi.DataPoint) []value {
		// Prefer a skin sensor; a reading without a sensor type counts as
		// skin, but never the device's internal temperature.
		var pick *healthapi.SkinTemperatureReading
		for i, r := range p.SkinTemperatureSensors.SensorData {
			switch {
			case r.Metadata != nil && r.Metadata.SensorType == "SKIN_TEMPERATURE_SENSOR":
				return one(skinTemp, r.TemperatureCelsius)
			case pick == nil && (r.Metadata == nil || r.Metadata.SensorType == "" || r.Metadata.SensorType == "SENSOR_TYPE_UNSPECIFIED"):
				pick = &p.SkinTemperatureSensors.SensorData[i]
			}
		}
		if pick == nil {
			return nil
		}
		return one(skinTemp, pick.TemperatureCelsius)
	}},
	"daily-resting-heart-rate": {window: recent, newest: func(p healthapi.DataPoint) []value {
		return one(resting, float64(p.DailyRestingHeartRate.BeatsPerMinute))
	}},
	"daily-heart-rate-variability": {window: recent, newest: func(p healthapi.DataPoint) []value {
		d := p.DailyHeartRateVariability
		return slices.Concat(
			opt(dailyHRV, d.AverageMilliseconds, 1),
			opt(dailyDeepRMSSD, d.DeepSleepRMSSDMilliseconds, 1),
			opt(dailyNonRemHR, d.NonRemHeartRateBeatsPerMinute, 1),
			opt(dailyHRVEntropy, d.Entropy, 1))
	}},
	"daily-heart-rate-zones": {window: recent, newest: func(p healthapi.DataPoint) []value {
		var out []value
		for _, z := range p.DailyHeartRateZones.HeartRateZones {
			out = append(out, one(zoneMin, float64(z.MinBeatsPerMinute), label(z.Type))...)
			out = append(out, one(zoneMax, float64(z.MaxBeatsPerMinute), label(z.Type))...)
		}
		return out
	}},
	"daily-oxygen-saturation": {window: recent, newest: func(p healthapi.DataPoint) []value {
		d := p.DailyOxygenSaturation
		return []value{
			{desc: dailySpO2, v: d.AveragePercentage / 100, labels: []string{"average"}},
			{desc: dailySpO2, v: d.LowerBoundPercentage / 100, labels: []string{"lower_bound"}},
			{desc: dailySpO2, v: d.UpperBoundPercentage / 100, labels: []string{"upper_bound"}},
		}
	}},
	"daily-respiratory-rate": {window: recent, newest: func(p healthapi.DataPoint) []value {
		return one(dailyRespiratory, p.DailyRespiratoryRate.BreathsPerMinute)
	}},
	"daily-sleep-temperature-derivations": {window: recent, newest: func(p healthapi.DataPoint) []value {
		d := p.DailySleepTemperatureDerivations
		out := one(sleepTemp, d.NightlyTemperatureCelsius, "nightly")
		if b := d.BaselineTemperatureCelsius; b != nil {
			out = append(out, one(sleepTemp, *b, "baseline")...)
		}
		return out
	}},
	"sleep": {window: recent, newest: func(p healthapi.DataPoint) []value {
		s := p.Sleep.Summary
		out := []value{
			{desc: sleepAsleep, v: minutesToSeconds(s.MinutesAsleep)},
			{desc: sleepAwake, v: minutesToSeconds(s.MinutesAwake)},
			{desc: sleepPeriod, v: minutesToSeconds(s.MinutesInSleepPeriod)},
			{desc: sleepLatency, v: minutesToSeconds(s.MinutesToFallAsleep)},
		}
		stages := map[string]float64{}
		for _, st := range s.StagesSummary {
			stages[label(st.Type)] += minutesToSeconds(st.Minutes)
		}
		return append(out, perLabel(sleepStage, nil, stages)...)
	}},

	"weight": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(weight, p.Weight.WeightGrams)
	}},
	"body-fat": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(bodyFat, p.BodyFat.Percentage/100)
	}},
	"height": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(height, float64(p.Height.HeightMillimeters)/1000)
	}},
	"blood-glucose": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(bloodGlucose, p.BloodGlucose.MilligramsPerDeciliter)
	}},
	"core-body-temperature": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(bodyTemp, p.CoreBodyTemperature.TemperatureCelsius)
	}},
	"vo2-max": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(vo2Max, p.VO2Max.VO2Max)
	}},
	"daily-vo2-max": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(dailyVO2Max, p.DailyVO2Max.VO2Max)
	}},
	"run-vo2-max": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(runVO2Max, p.RunVO2Max.RunVO2Max)
	}},
	"speed": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(speed, float64(p.Speed.MillimetersPerSecond)/1000)
	}},
	"step-cadence": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(cadence, float64(p.StepCadence.StepsPerMinute))
	}},
	"stride-length": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(stride, float64(p.StrideLength.Millimeters)/1000)
	}},
	"running-vertical-oscillation": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		return one(verticalOsc, p.RunningVerticalOscillation.Millimeters/1000)
	}},
	"exercise": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		e := p.Exercise
		out := one(exInfo, 1, label(e.ExerciseType), e.DisplayName)
		if d, err := time.ParseDuration(e.ActiveDuration); err == nil {
			out = append(out, one(exActive, d.Seconds())...)
		}
		m := e.MetricsSummary
		return slices.Concat(out,
			opt(exEnergy, m.CaloriesKcal, 1),
			opt(exDistance, m.DistanceMillimeters, 0.001),
			opt(exSteps, m.Steps, 1),
			opt(exHeartRate, m.AverageHeartRateBeatsPerMinute, 1))
	}},
	"mindfulness-session": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		m := p.MindfulnessSession
		out := one(mindSeconds, m.Interval.Duration().Seconds())
		if m.HeartRateSummary != nil {
			out = append(out, one(mindHeartRate, float64(m.HeartRateSummary.AverageBeatsPerMinute))...)
		}
		return out
	}},
	"electrocardiogram": {window: sparse, newest: func(p healthapi.DataPoint) []value {
		e := p.Electrocardiogram
		return append(one(ecgInfo, 1, label(e.ResultClassification)), opt(ecgHeartRate, e.BeatsPerMinuteAvg, 1)...)
	}},
	"heart-rate-notification": {window: sparse, stamp: true, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		counts := map[string]float64{}
		for _, p := range pts {
			counts[label(p.HeartRateNotification.NotificationType)]++
		}
		return perLabel(hrNotifications, []string{"high", "low"}, counts)
	}},
	"irregular-rhythm-notification": {window: sparse, stamp: true, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return one(irnCount, float64(len(pts)))
	}},

	"steps": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return one(steps, sum(pts, func(p healthapi.DataPoint) float64 { return float64(p.Steps.Count) }))
	}},
	"distance": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return one(distance, sum(pts, func(p healthapi.DataPoint) float64 { return float64(p.Distance.Millimeters) / 1000 }))
	}},
	"floors": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return one(floors, sum(pts, func(p healthapi.DataPoint) float64 { return float64(p.Floors.Count) }))
	}},
	"altitude": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return one(altitude, sum(pts, func(p healthapi.DataPoint) float64 { return float64(p.Altitude.GainMillimeters) / 1000 }))
	}},
	"active-energy-burned": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return one(activeEnergy, sum(pts, func(p healthapi.DataPoint) float64 { return p.ActiveEnergyBurned.Kcal }))
	}},
	"active-minutes": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		sums := map[string]float64{}
		for _, p := range pts {
			for _, l := range p.ActiveMinutes.ByActivityLevel {
				sums[label(l.ActivityLevel)] += minutesToSeconds(l.ActiveMinutes)
			}
		}
		return perLabel(activeTime, []string{"light", "moderate", "vigorous"}, sums)
	}},
	"active-zone-minutes": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		sums := map[string]float64{}
		for _, p := range pts {
			sums[label(p.ActiveZoneMinutes.HeartRateZone)] += float64(p.ActiveZoneMinutes.ActiveZoneMinutes)
		}
		return perLabel(azm, []string{"fat_burn", "cardio", "peak"}, sums)
	}},
	"activity-level": {window: today, spans: true, all: func(pts []healthapi.DataPoint, from time.Time) []value {
		sums := map[string]float64{}
		for _, p := range pts {
			sums[label(p.ActivityLevel.Type)] += secondsFrom(p.ActivityLevel.Interval, from)
		}
		return perLabel(activityTime, []string{"sedentary", "lightly_active", "moderately_active", "very_active"}, sums)
	}},
	"sedentary-period": {window: today, spans: true, all: func(pts []healthapi.DataPoint, from time.Time) []value {
		return one(sedentary, sum(pts, func(p healthapi.DataPoint) float64 { return secondsFrom(p.SedentaryPeriod.Interval, from) }))
	}},
	"time-in-heart-rate-zone": {window: today, spans: true, all: func(pts []healthapi.DataPoint, from time.Time) []value {
		sums := map[string]float64{}
		for _, p := range pts {
			sums[label(p.TimeInHeartRateZone.Type)] += secondsFrom(p.TimeInHeartRateZone.Interval, from)
		}
		return perLabel(zoneTime, []string{"light", "moderate", "vigorous", "peak"}, sums)
	}},
	"swim-lengths-data": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return append(one(swimLengths, float64(len(pts))),
			one(swimStrokes, sum(pts, func(p healthapi.DataPoint) float64 { return float64(p.SwimLengthsData.StrokeCount) }))...)
	}},
	"hydration-log": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		return one(hydration, sum(pts, func(p healthapi.DataPoint) float64 { return p.HydrationLog.AmountConsumed.Milliliters / 1000 }))
	}},
	"nutrition-log": {window: today, all: func(pts []healthapi.DataPoint, _ time.Time) []value {
		var kcal float64
		grams := map[string]float64{}
		for _, p := range pts {
			n := p.NutritionLog
			if n.Energy != nil {
				kcal += n.Energy.Kcal
			}
			if n.TotalCarbohydrate != nil {
				grams["carbohydrate"] += n.TotalCarbohydrate.Grams
			}
			if n.TotalFat != nil {
				grams["fat"] += n.TotalFat.Grams
			}
			for _, nu := range n.Nutrients {
				if nu.Nutrient == "PROTEIN" {
					grams["protein"] += nu.Quantity.Grams
				}
			}
		}
		return append(one(nutritionKc, kcal), perLabel(nutritionG, []string{"carbohydrate", "fat", "protein"}, grams)...)
	}},
}
