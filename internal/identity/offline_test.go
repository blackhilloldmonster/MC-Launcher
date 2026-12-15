package identity

import "testing"

func TestUUIDVectors(t *testing.T) {
	cases := map[string]string{
		"Notch":      "b50ad385-829d-3141-a216-7e7d7539ba7f",
		"Steve":      "5627dd98-e6be-3c21-b8a8-e92344183641",
		"TestPlayer": "bb77495a-a740-3169-a238-69654c8bd2c1",
	}
	for name, want := range cases {
		got, err := UUID(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Fatalf("%s: got %s, want %s", name, got, want)
		}
	}
}

func TestValidateName(t *testing.T) {
	valid := []string{"Steve", "abc", "A_1", "1234567890123456"}
	for _, name := range valid {
		if err := ValidateName(name); err != nil {
			t.Fatalf("%q should be valid: %v", name, err)
		}
	}
	invalid := []string{"ab", "12345678901234567", "bad name", "名字", "a-b"}
	for _, name := range invalid {
		if err := ValidateName(name); err == nil {
			t.Fatalf("%q should be invalid", name)
		}
	}
}
