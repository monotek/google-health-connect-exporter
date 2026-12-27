package healthapi

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// DataType is a data type ID as used in API paths, e.g. "heart-rate".
// See https://developers.google.com/health/data-types
type DataType string

// kind says which time field a data type's list filter uses.
type kind int

const (
	sample         kind = iota // sample_time.physical_time
	interval                   // interval.start_time
	daily                      // date
	civilSession               // interval.civil_start_time, in local time
	endTimeSession             // interval.end_time (sleep)
)

const scopePrefix = "https://www.googleapis.com/auth/googlehealth."

// OAuth scopes, see https://developers.google.com/health/scopes
const (
	scopeActivity    = scopePrefix + "activity_and_fitness.readonly"
	scopeHealth      = scopePrefix + "health_metrics_and_measurements.readonly"
	scopeSleep       = scopePrefix + "sleep.readonly"
	scopeNutrition   = scopePrefix + "nutrition.readonly"
	scopeMindfulness = scopePrefix + "mindfulness.readonly"
	scopeECG         = scopePrefix + "ecg.readonly"
	scopeIRN         = scopePrefix + "irn.readonly"
)

// spec describes how to query a data type.
type spec struct {
	kind      kind
	scope     string
	extra     []string // further scopes some fields need
	beta      bool     // only in v4beta
	reconcile bool     // supports dataPoints:reconcile
}

// specs lists the readable data types. Methods, kinds and scopes follow
// https://developers.google.com/health/data-types
var specs = map[DataType]spec{
	// Health metrics and measurements.
	"heart-rate":                          {kind: sample, scope: scopeHealth, reconcile: true},
	"heart-rate-variability":              {kind: sample, scope: scopeHealth, reconcile: true},
	"oxygen-saturation":                   {kind: sample, scope: scopeHealth, reconcile: true},
	"respiratory-rate-sleep-summary":      {kind: sample, scope: scopeHealth, reconcile: true},
	"weight":                              {kind: sample, scope: scopeHealth, reconcile: true},
	"body-fat":                            {kind: sample, scope: scopeHealth, reconcile: true},
	"height":                              {kind: sample, scope: scopeHealth, reconcile: true},
	"blood-glucose":                       {kind: sample, scope: scopeHealth, reconcile: true},
	"core-body-temperature":               {kind: sample, scope: scopeHealth, reconcile: true},
	"skin-temperature-sensors":            {kind: sample, scope: scopeHealth, beta: true},
	"daily-resting-heart-rate":            {kind: daily, scope: scopeHealth, reconcile: true},
	"daily-heart-rate-variability":        {kind: daily, scope: scopeHealth, reconcile: true},
	"daily-heart-rate-zones":              {kind: daily, scope: scopeHealth, reconcile: true},
	"daily-oxygen-saturation":             {kind: daily, scope: scopeHealth, reconcile: true},
	"daily-respiratory-rate":              {kind: daily, scope: scopeHealth, reconcile: true},
	"daily-sleep-temperature-derivations": {kind: daily, scope: scopeHealth, reconcile: true},
	"heart-rate-notification":             {kind: interval, scope: scopeHealth, beta: true},
	// Activity and fitness.
	"steps":                        {kind: interval, scope: scopeActivity, reconcile: true},
	"distance":                     {kind: interval, scope: scopeActivity, reconcile: true},
	"floors":                       {kind: interval, scope: scopeActivity, reconcile: true},
	"altitude":                     {kind: interval, scope: scopeActivity, reconcile: true},
	"active-energy-burned":         {kind: interval, scope: scopeActivity, reconcile: true},
	"active-minutes":               {kind: interval, scope: scopeActivity, reconcile: true},
	"active-zone-minutes":          {kind: interval, scope: scopeActivity, reconcile: true},
	"activity-level":               {kind: interval, scope: scopeActivity, reconcile: true},
	"sedentary-period":             {kind: interval, scope: scopeActivity, reconcile: true},
	"time-in-heart-rate-zone":      {kind: interval, scope: scopeActivity, reconcile: true},
	"swim-lengths-data":            {kind: interval, scope: scopeActivity, reconcile: true},
	"vo2-max":                      {kind: sample, scope: scopeActivity, reconcile: true},
	"run-vo2-max":                  {kind: sample, scope: scopeActivity, reconcile: true},
	"daily-vo2-max":                {kind: daily, scope: scopeActivity, reconcile: true},
	"speed":                        {kind: sample, scope: scopeActivity, beta: true, reconcile: true},
	"step-cadence":                 {kind: sample, scope: scopeActivity, beta: true, reconcile: true},
	"stride-length":                {kind: sample, scope: scopeActivity, beta: true, reconcile: true},
	"running-vertical-oscillation": {kind: sample, scope: scopeActivity, beta: true, reconcile: true},
	"exercise":                     {kind: civilSession, scope: scopeActivity, reconcile: true},
	// Other scopes.
	"sleep":         {kind: endTimeSession, scope: scopeSleep, reconcile: true},
	"hydration-log": {kind: civilSession, scope: scopeNutrition, reconcile: true},
	"nutrition-log": {kind: civilSession, scope: scopeNutrition, reconcile: true},
	// heartRateSummary needs the health metrics scope as well.
	"mindfulness-session":           {kind: civilSession, scope: scopeMindfulness, extra: []string{scopeHealth}, beta: true, reconcile: true},
	"electrocardiogram":             {kind: interval, scope: scopeECG},
	"irregular-rhythm-notification": {kind: civilSession, scope: scopeIRN},
}

func lookup(dt DataType) (spec, error) {
	s, ok := specs[dt]
	if !ok {
		return spec{}, fmt.Errorf("unknown data type %q", dt)
	}
	return s, nil
}

// Scopes returns the OAuth scopes needed to read the data types, sorted and
// without duplicates.
func Scopes(dts []DataType) ([]string, error) {
	var scopes []string
	for _, dt := range dts {
		s, err := lookup(dt)
		if err != nil {
			return nil, err
		}
		scopes = append(scopes, s.scope)
		scopes = append(scopes, s.extra...)
	}
	slices.Sort(scopes)
	return slices.Compact(scopes), nil
}

// unionField is the data point's JSON key for dt: "heart-rate" -> "heartRate".
func (dt DataType) unionField() string {
	parts := strings.Split(string(dt), "-")
	for i := 1; i < len(parts); i++ {
		r := []rune(parts[i])
		r[0] = unicode.ToUpper(r[0])
		parts[i] = string(r)
	}
	return strings.Join(parts, "")
}

// filterField is dt's name in list filters: "heart-rate" -> "heart_rate".
func (dt DataType) filterField() string { return strings.ReplaceAll(string(dt), "-", "_") }
