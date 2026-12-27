package healthapi

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// DataPoint is one data point. Exactly one of the data type fields is set;
// Time is when it was recorded: the sample time, the end of the interval,
// or midnight of the day for daily types.
//
// Only the fields the exporter uses are decoded. Field names and types
// follow https://developers.google.com/health/reference/rest/v4/users.dataTypes.dataPoints
type DataPoint struct {
	Time time.Time `json:"-"`

	HeartRate                        *HeartRate                        `json:"heartRate"`
	HeartRateVariability             *HeartRateVariability             `json:"heartRateVariability"`
	OxygenSaturation                 *OxygenSaturation                 `json:"oxygenSaturation"`
	RespiratoryRateSleepSummary      *RespiratoryRateSleepSummary      `json:"respiratoryRateSleepSummary"`
	Weight                           *Weight                           `json:"weight"`
	BodyFat                          *BodyFat                          `json:"bodyFat"`
	Height                           *Height                           `json:"height"`
	BloodGlucose                     *BloodGlucose                     `json:"bloodGlucose"`
	CoreBodyTemperature              *CoreBodyTemperature              `json:"coreBodyTemperature"`
	SkinTemperatureSensors           *SkinTemperatureSensors           `json:"skinTemperatureSensors"`
	DailyRestingHeartRate            *DailyRestingHeartRate            `json:"dailyRestingHeartRate"`
	DailyHeartRateVariability        *DailyHeartRateVariability        `json:"dailyHeartRateVariability"`
	DailyHeartRateZones              *DailyHeartRateZones              `json:"dailyHeartRateZones"`
	DailyOxygenSaturation            *DailyOxygenSaturation            `json:"dailyOxygenSaturation"`
	DailyRespiratoryRate             *DailyRespiratoryRate             `json:"dailyRespiratoryRate"`
	DailySleepTemperatureDerivations *DailySleepTemperatureDerivations `json:"dailySleepTemperatureDerivations"`
	HeartRateNotification            *HeartRateNotification            `json:"heartRateNotification"`
	Steps                            *Steps                            `json:"steps"`
	Distance                         *Distance                         `json:"distance"`
	Floors                           *Floors                           `json:"floors"`
	Altitude                         *Altitude                         `json:"altitude"`
	ActiveEnergyBurned               *ActiveEnergyBurned               `json:"activeEnergyBurned"`
	ActiveMinutes                    *ActiveMinutes                    `json:"activeMinutes"`
	ActiveZoneMinutes                *ActiveZoneMinutes                `json:"activeZoneMinutes"`
	ActivityLevel                    *ActivityLevel                    `json:"activityLevel"`
	SedentaryPeriod                  *SedentaryPeriod                  `json:"sedentaryPeriod"`
	TimeInHeartRateZone              *TimeInHeartRateZone              `json:"timeInHeartRateZone"`
	SwimLengthsData                  *SwimLengthsData                  `json:"swimLengthsData"`
	VO2Max                           *VO2Max                           `json:"vo2Max"`
	RunVO2Max                        *RunVO2Max                        `json:"runVo2Max"`
	DailyVO2Max                      *DailyVO2Max                      `json:"dailyVo2Max"`
	Speed                            *Speed                            `json:"speed"`
	StepCadence                      *StepCadence                      `json:"stepCadence"`
	StrideLength                     *StrideLength                     `json:"strideLength"`
	RunningVerticalOscillation       *RunningVerticalOscillation       `json:"runningVerticalOscillation"`
	Exercise                         *Exercise                         `json:"exercise"`
	Sleep                            *Sleep                            `json:"sleep"`
	HydrationLog                     *HydrationLog                     `json:"hydrationLog"`
	NutritionLog                     *NutritionLog                     `json:"nutritionLog"`
	MindfulnessSession               *MindfulnessSession               `json:"mindfulnessSession"`
	Electrocardiogram                *Electrocardiogram                `json:"electrocardiogram"`
	IrregularRhythmNotification      *IrregularRhythmNotification      `json:"irregularRhythmNotification"`
}

// has reports whether the member with the JSON key is set.
func (p *DataPoint) has(key string) bool {
	v := reflect.ValueOf(p).Elem()
	for i := range v.NumField() {
		if tag, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ","); tag == key {
			return !v.Field(i).IsNil()
		}
	}
	return false
}

// Int64 decodes an int64, which the API serializes as a JSON string.
type Int64 int64

// UnmarshalJSON accepts "123" and 123.
func (i *Int64) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		var n int64
		if err := json.Unmarshal(b, &n); err != nil {
			return err
		}
		*i = Int64(n)
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	*i = Int64(n)
	return err
}

// Timing holds the time fields of a data point; every data type has one.
type Timing struct {
	SampleTime *SampleTime `json:"sampleTime,omitempty"`
	Interval   *Interval   `json:"interval,omitempty"`
	Date       *Date       `json:"date,omitempty"`
}

// SampleTime is the time of a sample.
type SampleTime struct {
	PhysicalTime time.Time `json:"physicalTime"`
}

// Interval is the time span of an interval or session.
type Interval struct {
	StartTime time.Time `json:"startTime"`
	EndTime   time.Time `json:"endTime"`
}

// Duration returns the length of the interval.
func (i *Interval) Duration() time.Duration {
	if i == nil || i.EndTime.Before(i.StartTime) {
		return 0
	}
	return i.EndTime.Sub(i.StartTime)
}

// Date is a calendar day.
type Date struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// at returns when the point was recorded; daily points map to midnight in
// loc.
func (t Timing) at(loc *time.Location) time.Time {
	switch {
	case t.SampleTime != nil:
		return t.SampleTime.PhysicalTime
	case t.Interval != nil && !t.Interval.EndTime.IsZero():
		return t.Interval.EndTime
	case t.Interval != nil:
		return t.Interval.StartTime
	case t.Date != nil:
		return time.Date(t.Date.Year, time.Month(t.Date.Month), t.Date.Day, 0, 0, 0, 0, loc)
	}
	return time.Time{}
}

// HeartRate is a heart rate sample.
type HeartRate struct {
	Timing
	BeatsPerMinute Int64 `json:"beatsPerMinute"`
}

// HeartRateVariability is an HRV sample; RMSSD is absent on SDNN-only points.
type HeartRateVariability struct {
	Timing
	RMSSDMilliseconds *float64 `json:"rootMeanSquareOfSuccessiveDifferencesMilliseconds"`
}

// OxygenSaturation is an SpO2 sample.
type OxygenSaturation struct {
	Timing
	Percentage float64 `json:"percentage"`
}

// RespiratoryRateSleepSummary is the breathing rate during a sleep.
type RespiratoryRateSleepSummary struct {
	Timing
	FullSleepStats *RespiratoryRateStats `json:"fullSleepStats"`
}

// RespiratoryRateStats is the breathing rate during (part of) a sleep.
type RespiratoryRateStats struct {
	BreathsPerMinute float64 `json:"breathsPerMinute"`
}

// Weight is a body weight measurement.
type Weight struct {
	Timing
	WeightGrams float64 `json:"weightGrams"`
}

// BodyFat is a body fat measurement.
type BodyFat struct {
	Timing
	Percentage float64 `json:"percentage"`
}

// Height is a body height measurement.
type Height struct {
	Timing
	HeightMillimeters Int64 `json:"heightMillimeters"`
}

// BloodGlucose is a blood glucose measurement.
type BloodGlucose struct {
	Timing
	MilligramsPerDeciliter float64 `json:"bloodGlucoseMilligramsPerDeciliter"`
}

// CoreBodyTemperature is a body temperature measurement.
type CoreBodyTemperature struct {
	Timing
	TemperatureCelsius float64 `json:"temperatureCelsius"`
}

// SkinTemperatureSensors holds skin temperature readings of one sample.
type SkinTemperatureSensors struct {
	Timing
	SensorData []SkinTemperatureReading `json:"sensorData"`
}

// SkinTemperatureReading is the reading of one sensor.
type SkinTemperatureReading struct {
	TemperatureCelsius float64         `json:"temperatureCelsius"`
	Metadata           *SensorMetadata `json:"metadata"`
}

// SensorMetadata says which sensor took a reading, e.g. SKIN_TEMPERATURE_SENSOR
// or INTERNAL_DEVICE_TEMPERATURE_SENSOR.
type SensorMetadata struct {
	SensorType string `json:"sensorType"`
}

// DailyRestingHeartRate is the resting heart rate of a day.
type DailyRestingHeartRate struct {
	Timing
	BeatsPerMinute Int64 `json:"beatsPerMinute"`
}

// DailyHeartRateVariability is the HRV summary of a day; any field may be unset.
type DailyHeartRateVariability struct {
	Timing
	AverageMilliseconds           *float64 `json:"averageHeartRateVariabilityMilliseconds"`
	NonRemHeartRateBeatsPerMinute *Int64   `json:"nonRemHeartRateBeatsPerMinute"`
	Entropy                       *float64 `json:"entropy"`
	DeepSleepRMSSDMilliseconds    *float64 `json:"deepSleepRootMeanSquareOfSuccessiveDifferencesMilliseconds"`
}

// DailyHeartRateZones are the heart rate zone limits of a day.
type DailyHeartRateZones struct {
	Timing
	HeartRateZones []HeartRateZone `json:"heartRateZones"`
}

// HeartRateZone is the heart rate range of one zone.
type HeartRateZone struct {
	Type              string `json:"heartRateZoneType"`
	MinBeatsPerMinute Int64  `json:"minBeatsPerMinute"`
	MaxBeatsPerMinute Int64  `json:"maxBeatsPerMinute"`
}

// DailyOxygenSaturation is the SpO2 summary of a day.
type DailyOxygenSaturation struct {
	Timing
	AveragePercentage    float64 `json:"averagePercentage"`
	LowerBoundPercentage float64 `json:"lowerBoundPercentage"`
	UpperBoundPercentage float64 `json:"upperBoundPercentage"`
}

// DailyRespiratoryRate is the breathing rate of a day.
type DailyRespiratoryRate struct {
	Timing
	BreathsPerMinute float64 `json:"breathsPerMinute"`
}

// DailySleepTemperatureDerivations is the skin temperature during a night.
type DailySleepTemperatureDerivations struct {
	Timing
	NightlyTemperatureCelsius  float64  `json:"nightlyTemperatureCelsius"`
	BaselineTemperatureCelsius *float64 `json:"baselineTemperatureCelsius"`
}

// HeartRateNotification is a high or low heart rate alert.
type HeartRateNotification struct {
	Timing
	NotificationType           string `json:"notificationType"`
	ThresholdBeatsPerMinute    Int64  `json:"thresholdBeatsPerMinute"`
	TriggerValueBeatsPerMinute Int64  `json:"triggerValueBeatsPerMinute"`
}

// Steps are the steps of an interval.
type Steps struct {
	Timing
	Count Int64 `json:"count"`
}

// Distance is the distance covered in an interval.
type Distance struct {
	Timing
	Millimeters Int64 `json:"millimeters"`
}

// Floors are the floors climbed in an interval.
type Floors struct {
	Timing
	Count Int64 `json:"count"`
}

// Altitude is the elevation gained (or lost, if negative) in an interval.
type Altitude struct {
	Timing
	GainMillimeters Int64 `json:"gainMillimeters"`
}

// ActiveEnergyBurned is the active energy burned in an interval.
type ActiveEnergyBurned struct {
	Timing
	Kcal float64 `json:"kcal"`
}

// ActiveMinutes are the active minutes per activity level in an interval.
type ActiveMinutes struct {
	Timing
	ByActivityLevel []ActiveMinutesAtLevel `json:"activeMinutesByActivityLevel"`
}

// ActiveMinutesAtLevel are the active minutes at one activity level.
type ActiveMinutesAtLevel struct {
	ActivityLevel string `json:"activityLevel"`
	ActiveMinutes Int64  `json:"activeMinutes"`
}

// ActiveZoneMinutes are active zone minutes earned in an interval.
type ActiveZoneMinutes struct {
	Timing
	HeartRateZone     string `json:"heartRateZone"`
	ActiveZoneMinutes Int64  `json:"activeZoneMinutes"`
}

// ActivityLevel is the activity level during an interval.
type ActivityLevel struct {
	Timing
	Type string `json:"activityLevelType"`
}

// SedentaryPeriod is an interval without activity.
type SedentaryPeriod struct {
	Timing
}

// TimeInHeartRateZone is an interval spent in a heart rate zone.
type TimeInHeartRateZone struct {
	Timing
	Type string `json:"heartRateZoneType"`
}

// SwimLengthsData is one swum length.
type SwimLengthsData struct {
	Timing
	SwimStrokeType string `json:"swimStrokeType"`
	StrokeCount    Int64  `json:"strokeCount"`
}

// VO2Max is a VO2 max estimate in ml/kg/min.
type VO2Max struct {
	Timing
	VO2Max float64 `json:"vo2Max"`
}

// RunVO2Max is a VO2 max estimate from a run in ml/kg/min.
type RunVO2Max struct {
	Timing
	RunVO2Max float64 `json:"runVo2Max"`
}

// DailyVO2Max is the VO2 max estimate of a day in ml/kg/min.
type DailyVO2Max struct {
	Timing
	VO2Max float64 `json:"vo2Max"`
}

// Speed is a speed sample.
type Speed struct {
	Timing
	MillimetersPerSecond Int64 `json:"millimetersPerSecond"`
}

// StepCadence is a step cadence sample.
type StepCadence struct {
	Timing
	StepsPerMinute Int64 `json:"stepsPerMinute"`
}

// StrideLength is a stride length sample.
type StrideLength struct {
	Timing
	Millimeters Int64 `json:"millimeters"`
}

// RunningVerticalOscillation is a vertical oscillation sample.
type RunningVerticalOscillation struct {
	Timing
	Millimeters float64 `json:"millimeters"`
}

// Exercise is a workout session.
type Exercise struct {
	Timing
	ExerciseType   string          `json:"exerciseType"`
	DisplayName    string          `json:"displayName"`
	ActiveDuration string          `json:"activeDuration"` // e.g. "2400s"
	MetricsSummary ExerciseSummary `json:"metricsSummary"`
}

// ExerciseSummary holds a workout's totals; any of them may be unset.
type ExerciseSummary struct {
	CaloriesKcal                   *float64 `json:"caloriesKcal"`
	DistanceMillimeters            *float64 `json:"distanceMillimeters"`
	Steps                          *Int64   `json:"steps"`
	AverageHeartRateBeatsPerMinute *Int64   `json:"averageHeartRateBeatsPerMinute"`
}

// Sleep is a sleep session.
type Sleep struct {
	Timing
	Summary SleepSummary `json:"summary"`
}

// SleepSummary holds a sleep's totals in minutes.
type SleepSummary struct {
	MinutesAsleep        Int64               `json:"minutesAsleep"`
	MinutesAwake         Int64               `json:"minutesAwake"`
	MinutesInSleepPeriod Int64               `json:"minutesInSleepPeriod"`
	MinutesToFallAsleep  Int64               `json:"minutesToFallAsleep"`
	StagesSummary        []SleepStageSummary `json:"stagesSummary"`
}

// SleepStageSummary is the time spent in one sleep stage.
type SleepStageSummary struct {
	Type    string `json:"type"`
	Minutes Int64  `json:"minutes"`
}

// HydrationLog is a logged drink.
type HydrationLog struct {
	Timing
	AmountConsumed Volume `json:"amountConsumed"`
}

// Volume is a volume quantity.
type Volume struct {
	Milliliters float64 `json:"milliliters"`
}

// NutritionLog is a logged meal or food.
type NutritionLog struct {
	Timing
	Energy            *Energy    `json:"energy"`
	TotalCarbohydrate *Grams     `json:"totalCarbohydrate"`
	TotalFat          *Grams     `json:"totalFat"`
	Nutrients         []Nutrient `json:"nutrients"`
}

// Energy is an energy quantity.
type Energy struct {
	Kcal float64 `json:"kcal"`
}

// Nutrient is the amount of one nutrient, e.g. PROTEIN.
type Nutrient struct {
	Nutrient string `json:"nutrient"`
	Quantity Grams  `json:"quantity"`
}

// Grams is a weight quantity.
type Grams struct {
	Grams float64 `json:"grams"`
}

// MindfulnessSession is a meditation or breathing session.
type MindfulnessSession struct {
	Timing
	HeartRateSummary *HeartRateSummary `json:"heartRateSummary"`
}

// HeartRateSummary is the heart rate during a session.
type HeartRateSummary struct {
	AverageBeatsPerMinute Int64 `json:"averageBeatsPerMinute"`
}

// Electrocardiogram is an ECG recording.
type Electrocardiogram struct {
	Timing
	ResultClassification string `json:"resultClassification"`
	BeatsPerMinuteAvg    *Int64 `json:"beatsPerMinuteAvg"`
}

// IrregularRhythmNotification is an irregular heart rhythm alert.
type IrregularRhythmNotification struct {
	Timing
}
