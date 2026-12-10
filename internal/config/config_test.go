package config

import "testing"

func TestRequired(t *testing.T) {
	t.Setenv("JR_TEST_SET", "value")
	t.Setenv("JR_TEST_EMPTY", "")

	if got, err := Required("JR_TEST_SET"); err != nil || got != "value" {
		t.Errorf(`Required(set) = %q, %v; want "value", nil`, got, err)
	}
	if _, err := Required("JR_TEST_EMPTY"); err == nil {
		t.Error("Required(empty) = nil error, want error")
	}
	if _, err := Required("JR_TEST_UNSET_9f2c"); err == nil {
		t.Error("Required(unset) = nil error, want error")
	}
}

func TestString(t *testing.T) {
	t.Setenv("JR_TEST_SET", "value")
	t.Setenv("JR_TEST_EMPTY", "")

	tests := []struct{ key, want string }{
		{"JR_TEST_SET", "value"},
		{"JR_TEST_EMPTY", "fallback"},
		{"JR_TEST_UNSET_9f2c", "fallback"},
	}
	for _, tt := range tests {
		if got := String(tt.key, "fallback"); got != tt.want {
			t.Errorf("String(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}
