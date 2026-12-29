package envconfig

import "testing"

func TestValuePrefersNewNameAndFallsBackToLegacy(t *testing.T) {
	const primary = "TAYPZA_TEST_VALUE"
	const legacy = "VOXTYPE_TEST_VALUE"
	t.Setenv(primary, "")
	t.Setenv(legacy, " legacy ")
	if got := Value(primary, legacy); got != "legacy" {
		t.Fatalf("legacy fallback = %q, want legacy", got)
	}

	t.Setenv(primary, " new ")
	if got := Value(primary, legacy); got != "new" {
		t.Fatalf("primary precedence = %q, want new", got)
	}

	t.Setenv(primary, "")
	if got := Value(primary, legacy, "OTHER_LEGACY"); got != "legacy" {
		t.Fatalf("legacy order = %q, want legacy", got)
	}
}

func TestEnabledHonorsPrimaryDisableValue(t *testing.T) {
	const primary = "TAYPZA_TEST_FLAG"
	const legacy = "VOXTYPE_TEST_FLAG"
	t.Setenv(legacy, "1")
	t.Setenv(primary, "")
	if !Enabled(primary, legacy) {
		t.Fatal("legacy flag should enable the feature")
	}
	t.Setenv(primary, "0")
	if Enabled(primary, legacy) {
		t.Fatal("primary 0 should override legacy 1")
	}
	t.Setenv(primary, "1")
	if !Enabled(primary, legacy) {
		t.Fatal("primary 1 should enable the feature")
	}
}
