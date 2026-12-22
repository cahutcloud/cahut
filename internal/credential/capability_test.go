package credential

import "testing"

func TestCapability(t *testing.T) {
	key, data := []byte("a key"), []byte("four")
	signed := SignCapability(key, "file", data, "photo.jpg")
	if got, ok := VerifyCapability(key, "file", signed, len(data), "photo.jpg"); !ok || string(got) != "four" {
		t.Fatalf("VerifyCapability = %q, %t, want %q", got, ok, data)
	}
	if string(data) != "four" {
		t.Errorf("SignCapability changed its data to %q", data)
	}
	for name, c := range map[string]struct {
		purpose, rest string
		size          int
	}{
		"another purpose":                 {"link", "photo.jpg", 4},
		"no purpose":                      {"", "photo.jpg", 4},
		"a purpose that takes the data":   {"file\x00four", "photo.jpg", 4},
		"another rest":                    {"file", "photo.png", 4},
		"another size":                    {"file", "photo.jpg", 5},
		"a size that takes the signature": {"file", "photo.jpg", 20},
	} {
		if got, ok := VerifyCapability(key, c.purpose, signed, c.size, c.rest); ok || got != nil {
			t.Errorf("the capability verifies with %s: %q", name, got)
		}
	}
}
