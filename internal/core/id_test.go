package core

import "testing"

func TestNewUUIDv4AndValidate(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		id, err := NewUUIDv4()
		if err != nil {
			t.Fatalf("NewUUIDv4 #%d: %v", i, err)
		}
		if err := ValidateUUIDv4(id); err != nil {
			t.Fatalf("ValidateUUIDv4(%q): %v", id, err)
		}
		if seen[id] {
			t.Fatalf("duplicate UUID generated: %q", id)
		}
		seen[id] = true
	}

	for _, bad := range []string{
		"",
		"not-a-uuid",
		"11111111-1111-1111-8111-111111111111", // version 1
		"11111111-1111-4111-0111-111111111111", // wrong variant
		"11111111-1111-4111-C111-111111111111", // uppercase
		"11111111-1111-4111-a111-11111111111A", // uppercase tail
		"11111111_1111_4111_a111_111111111111", // wrong separator
		"11111111-1111-4111-a111-11111111111",  // short
		"11111111-1111-4111-a111-1111111111110",
	} {
		if err := ValidateUUIDv4(bad); err == nil {
			t.Errorf("ValidateUUIDv4(%q) succeeded, want error", bad)
		}
	}
}
