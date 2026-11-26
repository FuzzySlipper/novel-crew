package service_test

import (
	"reflect"
	"testing"

	"novel-crew/internal/service"
)

func TestParseRange(t *testing.T) {
	order := []string{"s01", "s02", "s03", "s04", "s05"}
	cases := map[string][]string{
		"":                 order,
		"s03":              {"s03"},
		"s02..s04":         {"s02", "s03", "s04"},
		"s05, s01":         {"s01", "s05"},
		"s01,s03..s04,s03": {"s01", "s03", "s04"},
		"s02..s02":         {"s02"},
	}
	for spec, want := range cases {
		got, err := service.ParseRange(spec, order)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("ParseRange(%q) = %v, %v; want %v", spec, got, err, want)
		}
	}
	for _, bad := range []string{"s09", "s04..s02", "s01..s09", "nope.."} {
		if _, err := service.ParseRange(bad, order); err == nil {
			t.Errorf("ParseRange(%q) should fail", bad)
		}
	}
}
