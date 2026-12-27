package healthapi

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func f64(v float64) *float64 { return &v }
func i64(v int64) *Int64     { n := Int64(v); return &n }

// fixtureTimingJSON is the timing every fixture below carries.
const fixtureTimingJSON = `"sampleTime":{"physicalTime":"2026-12-26T08:00:00Z"}`

var fixtureTiming = Timing{SampleTime: &SampleTime{PhysicalTime: time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)}}

// decodeFixtures are API-shaped payloads (int64 values as JSON strings) and
// the value each must decode into. They catch wrong JSON tags and number
// types, which the signal tests can't, because those build structs directly.
var decodeFixtures = []struct {
	dt   DataType
	name string
	json string // the member's fields, without the timing
	want any
}{
	{dt: "heart-rate", json: `"beatsPerMinute":"62"`,
		want: HeartRate{Timing: fixtureTiming, BeatsPerMinute: 62}},
	{dt: "heart-rate-variability", json: `"rootMeanSquareOfSuccessiveDifferencesMilliseconds":41.5`,
		want: HeartRateVariability{Timing: fixtureTiming, RMSSDMilliseconds: f64(41.5)}},
	{dt: "heart-rate-variability", name: "SDNN only", json: `"standardDeviationMilliseconds":50`,
		want: HeartRateVariability{Timing: fixtureTiming}},
	{dt: "oxygen-saturation", json: `"percentage":97.5`,
		want: OxygenSaturation{Timing: fixtureTiming, Percentage: 97.5}},
	{dt: "respiratory-rate-sleep-summary", json: `"fullSleepStats":{"breathsPerMinute":14.2}`,
		want: RespiratoryRateSleepSummary{Timing: fixtureTiming, FullSleepStats: &RespiratoryRateStats{BreathsPerMinute: 14.2}}},
	{dt: "weight", json: `"weightGrams":72500.5`,
		want: Weight{Timing: fixtureTiming, WeightGrams: 72500.5}},
	{dt: "body-fat", json: `"percentage":18.4`,
		want: BodyFat{Timing: fixtureTiming, Percentage: 18.4}},
	{dt: "height", json: `"heightMillimeters":"1780"`,
		want: Height{Timing: fixtureTiming, HeightMillimeters: 1780}},
	{dt: "blood-glucose", json: `"bloodGlucoseMilligramsPerDeciliter":95.5`,
		want: BloodGlucose{Timing: fixtureTiming, MilligramsPerDeciliter: 95.5}},
	{dt: "core-body-temperature", json: `"temperatureCelsius":36.8`,
		want: CoreBodyTemperature{Timing: fixtureTiming, TemperatureCelsius: 36.8}},
	{dt: "skin-temperature-sensors",
		json: `"sensorData":[{"temperatureCelsius":33.1,"metadata":{"sensorType":"SKIN_TEMPERATURE_SENSOR"}},{"temperatureCelsius":30}]`,
		want: SkinTemperatureSensors{Timing: fixtureTiming, SensorData: []SkinTemperatureReading{
			{TemperatureCelsius: 33.1, Metadata: &SensorMetadata{SensorType: "SKIN_TEMPERATURE_SENSOR"}},
			{TemperatureCelsius: 30},
		}}},
	{dt: "daily-resting-heart-rate", json: `"beatsPerMinute":"54"`,
		want: DailyRestingHeartRate{Timing: fixtureTiming, BeatsPerMinute: 54}},
	{dt: "daily-heart-rate-variability",
		json: `"averageHeartRateVariabilityMilliseconds":38.5,"nonRemHeartRateBeatsPerMinute":"52","entropy":1.7,"deepSleepRootMeanSquareOfSuccessiveDifferencesMilliseconds":44.25`,
		want: DailyHeartRateVariability{Timing: fixtureTiming, AverageMilliseconds: f64(38.5), NonRemHeartRateBeatsPerMinute: i64(52),
			Entropy: f64(1.7), DeepSleepRMSSDMilliseconds: f64(44.25)}},
	{dt: "daily-heart-rate-variability", name: "average only", json: `"averageHeartRateVariabilityMilliseconds":38.5`,
		want: DailyHeartRateVariability{Timing: fixtureTiming, AverageMilliseconds: f64(38.5)}},
	{dt: "daily-heart-rate-zones",
		json: `"heartRateZones":[{"heartRateZoneType":"FAT_BURN","minBeatsPerMinute":"110","maxBeatsPerMinute":"135"}]`,
		want: DailyHeartRateZones{Timing: fixtureTiming, HeartRateZones: []HeartRateZone{{Type: "FAT_BURN", MinBeatsPerMinute: 110, MaxBeatsPerMinute: 135}}}},
	{dt: "daily-oxygen-saturation", json: `"averagePercentage":96.5,"lowerBoundPercentage":93,"upperBoundPercentage":99.5`,
		want: DailyOxygenSaturation{Timing: fixtureTiming, AveragePercentage: 96.5, LowerBoundPercentage: 93, UpperBoundPercentage: 99.5}},
	{dt: "daily-respiratory-rate", json: `"breathsPerMinute":15.5`,
		want: DailyRespiratoryRate{Timing: fixtureTiming, BreathsPerMinute: 15.5}},
	{dt: "daily-sleep-temperature-derivations", json: `"nightlyTemperatureCelsius":34.2,"baselineTemperatureCelsius":34`,
		want: DailySleepTemperatureDerivations{Timing: fixtureTiming, NightlyTemperatureCelsius: 34.2, BaselineTemperatureCelsius: f64(34)}},
	{dt: "daily-sleep-temperature-derivations", name: "no baseline", json: `"nightlyTemperatureCelsius":34.2`,
		want: DailySleepTemperatureDerivations{Timing: fixtureTiming, NightlyTemperatureCelsius: 34.2}},
	{dt: "heart-rate-notification", json: `"notificationType":"HIGH","thresholdBeatsPerMinute":"120","triggerValueBeatsPerMinute":"131"`,
		want: HeartRateNotification{Timing: fixtureTiming, NotificationType: "HIGH", ThresholdBeatsPerMinute: 120, TriggerValueBeatsPerMinute: 131}},
	{dt: "steps", json: `"count":"812"`,
		want: Steps{Timing: fixtureTiming, Count: 812}},
	{dt: "distance", json: `"millimeters":"640000"`,
		want: Distance{Timing: fixtureTiming, Millimeters: 640000}},
	{dt: "floors", json: `"count":"3"`,
		want: Floors{Timing: fixtureTiming, Count: 3}},
	{dt: "altitude", json: `"gainMillimeters":"-2500"`,
		want: Altitude{Timing: fixtureTiming, GainMillimeters: -2500}},
	{dt: "active-energy-burned", json: `"kcal":42.5`,
		want: ActiveEnergyBurned{Timing: fixtureTiming, Kcal: 42.5}},
	{dt: "active-minutes", json: `"activeMinutesByActivityLevel":[{"activityLevel":"MODERATE","activeMinutes":"12"}]`,
		want: ActiveMinutes{Timing: fixtureTiming, ByActivityLevel: []ActiveMinutesAtLevel{{ActivityLevel: "MODERATE", ActiveMinutes: 12}}}},
	{dt: "active-zone-minutes", json: `"heartRateZone":"CARDIO","activeZoneMinutes":"4"`,
		want: ActiveZoneMinutes{Timing: fixtureTiming, HeartRateZone: "CARDIO", ActiveZoneMinutes: 4}},
	{dt: "activity-level", json: `"activityLevelType":"LIGHT"`,
		want: ActivityLevel{Timing: fixtureTiming, Type: "LIGHT"}},
	{dt: "sedentary-period", json: ``,
		want: SedentaryPeriod{Timing: fixtureTiming}},
	{dt: "time-in-heart-rate-zone", json: `"heartRateZoneType":"PEAK"`,
		want: TimeInHeartRateZone{Timing: fixtureTiming, Type: "PEAK"}},
	{dt: "swim-lengths-data", json: `"swimStrokeType":"FREESTYLE","strokeCount":"18"`,
		want: SwimLengthsData{Timing: fixtureTiming, SwimStrokeType: "FREESTYLE", StrokeCount: 18}},
	{dt: "vo2-max", json: `"vo2Max":48.5`,
		want: VO2Max{Timing: fixtureTiming, VO2Max: 48.5}},
	{dt: "run-vo2-max", json: `"runVo2Max":51.25`,
		want: RunVO2Max{Timing: fixtureTiming, RunVO2Max: 51.25}},
	{dt: "daily-vo2-max", json: `"vo2Max":47.75`,
		want: DailyVO2Max{Timing: fixtureTiming, VO2Max: 47.75}},
	{dt: "speed", json: `"millimetersPerSecond":"2800"`,
		want: Speed{Timing: fixtureTiming, MillimetersPerSecond: 2800}},
	{dt: "step-cadence", json: `"stepsPerMinute":"168"`,
		want: StepCadence{Timing: fixtureTiming, StepsPerMinute: 168}},
	{dt: "stride-length", json: `"millimeters":"1150"`,
		want: StrideLength{Timing: fixtureTiming, Millimeters: 1150}},
	{dt: "running-vertical-oscillation", json: `"millimeters":82.5`,
		want: RunningVerticalOscillation{Timing: fixtureTiming, Millimeters: 82.5}},
	{dt: "exercise",
		json: `"exerciseType":"RUNNING","displayName":"Morning run","activeDuration":"2400s","metricsSummary":{"caloriesKcal":410.5,"distanceMillimeters":7200000,"steps":"6900","averageHeartRateBeatsPerMinute":"148"}`,
		want: Exercise{Timing: fixtureTiming, ExerciseType: "RUNNING", DisplayName: "Morning run", ActiveDuration: "2400s",
			MetricsSummary: ExerciseSummary{CaloriesKcal: f64(410.5), DistanceMillimeters: f64(7200000), Steps: i64(6900), AverageHeartRateBeatsPerMinute: i64(148)}}},
	{dt: "exercise", name: "no summary", json: `"exerciseType":"YOGA","activeDuration":"1800s"`,
		want: Exercise{Timing: fixtureTiming, ExerciseType: "YOGA", ActiveDuration: "1800s"}},
	{dt: "sleep",
		json: `"summary":{"minutesAsleep":"420","minutesAwake":"35","minutesInSleepPeriod":"455","minutesToFallAsleep":"12","stagesSummary":[{"type":"DEEP","minutes":"80"},{"type":"REM","minutes":"95"}]}`,
		want: Sleep{Timing: fixtureTiming, Summary: SleepSummary{MinutesAsleep: 420, MinutesAwake: 35, MinutesInSleepPeriod: 455, MinutesToFallAsleep: 12,
			StagesSummary: []SleepStageSummary{{Type: "DEEP", Minutes: 80}, {Type: "REM", Minutes: 95}}}}},
	{dt: "hydration-log", json: `"amountConsumed":{"milliliters":330.5}`,
		want: HydrationLog{Timing: fixtureTiming, AmountConsumed: Volume{Milliliters: 330.5}}},
	{dt: "nutrition-log",
		json: `"energy":{"kcal":650.5},"totalCarbohydrate":{"grams":80},"totalFat":{"grams":22.5},"nutrients":[{"nutrient":"PROTEIN","quantity":{"grams":31}}]`,
		want: NutritionLog{Timing: fixtureTiming, Energy: &Energy{Kcal: 650.5}, TotalCarbohydrate: &Grams{Grams: 80}, TotalFat: &Grams{Grams: 22.5},
			Nutrients: []Nutrient{{Nutrient: "PROTEIN", Quantity: Grams{Grams: 31}}}}},
	{dt: "nutrition-log", name: "energy only", json: `"energy":{"kcal":120.25}`,
		want: NutritionLog{Timing: fixtureTiming, Energy: &Energy{Kcal: 120.25}}},
	{dt: "mindfulness-session", json: `"heartRateSummary":{"averageBeatsPerMinute":"61"}`,
		want: MindfulnessSession{Timing: fixtureTiming, HeartRateSummary: &HeartRateSummary{AverageBeatsPerMinute: 61}}},
	{dt: "electrocardiogram", json: `"resultClassification":"SINUS_RHYTHM","beatsPerMinuteAvg":"64"`,
		want: Electrocardiogram{Timing: fixtureTiming, ResultClassification: "SINUS_RHYTHM", BeatsPerMinuteAvg: i64(64)}},
	{dt: "irregular-rhythm-notification", json: ``,
		want: IrregularRhythmNotification{Timing: fixtureTiming}},
}

func TestDecodeFixtures(t *testing.T) {
	for _, tc := range decodeFixtures {
		t.Run(strings.TrimSpace(string(tc.dt)+" "+tc.name), func(t *testing.T) {
			fields := fixtureTimingJSON
			if tc.json != "" {
				fields += "," + tc.json
			}
			raw := json.RawMessage(`{"` + tc.dt.unionField() + `":{` + fields + `}}`)
			p, ok, err := decodePoint(raw, tc.dt, time.UTC)
			if err != nil || !ok {
				t.Fatalf("ok=%v err=%v", ok, err)
			}
			if !p.Time.Equal(fixtureTiming.SampleTime.PhysicalTime) {
				t.Errorf("time = %v, want the sample time", p.Time)
			}
			got := member(t, p, tc.dt.unionField())
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("decoded\n %+v\nwant\n %+v", got, tc.want)
			}
		})
	}
}

// Every data type has a decoding fixture.
func TestEveryDataTypeHasADecodeFixture(t *testing.T) {
	have := map[DataType]bool{}
	for _, tc := range decodeFixtures {
		have[tc.dt] = true
	}
	for dt := range specs {
		if !have[dt] {
			t.Errorf("%s has no decode fixture", dt)
		}
	}
}

// member returns the value of the DataPoint field with the JSON key.
func member(t *testing.T, p DataPoint, key string) any {
	t.Helper()
	v := reflect.ValueOf(p)
	for i := range v.NumField() {
		if tag, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ","); tag == key {
			return v.Field(i).Elem().Interface()
		}
	}
	t.Fatalf("no DataPoint field for %q", key)
	return nil
}
