package netcap

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// The rules themselves are held by the shared vectors (level-, part-name- and encoded-). Here is what that file cannot say, or says only where the runner's
// repository is beside this one.

// nested is a small body with a password in it, sixteen texts deep. Sixteen is the most a test may build.
func nested(t *testing.T, how string) string {
	t.Helper()
	body := `{"password":"DUMMYNEST"}`
	for level := 0; level < 16; level++ {
		if how == "json" || how == "both" && level%2 == 1 {
			body = `["` + strings.NewReplacer(`\`, `\u005c`, `"`, `\u0022`).Replace(body) + `"]` // escapes of six characters: a level costs a few bytes, not twice as many
		} else {
			body = "a=" + strings.ReplaceAll(url.QueryEscape(body), "+", "%20")
		}
	}
	if len(body) < 400 || len(body) > 8<<10 {
		t.Fatalf("instrument guard: %d bytes", len(body))
	}
	return body
}

func TestATextInsideATextGrowsByNoMoreThanTheMask(t *testing.T) {
	for _, how := range []string{"json", "encoded", "both"} {
		body := nested(t, how)
		masked := maskBodyText(body, "text/plain")
		if strings.Contains(masked, "DUMMYNEST") || !strings.Contains(masked, Mask) {
			t.Errorf("%s: the password is there: %.300s", how, masked)
		}
		if len(masked) >= 2*len(body) {
			t.Errorf("%s: %d bytes became %d", how, len(body), len(masked))
		}
		if again := maskBodyText(masked, "text/plain"); again != masked {
			t.Errorf("%s: a second pass, as the runner makes one, changes it", how)
		}
	}
}

// WHAT HOLDS NOTHING KEEPS EVERY BYTE, also in spellings a server reads the same: small hex, an escape nobody needed, a + or a %20 for a space.
func TestAnEncodedValueWithNothingInItIsKeptAsItCame(t *testing.T) {
	for _, address := range []string{
		"https://h.example/p?next=https%3a%2f%2fh.example%2Fa%3Fb%3Dc&q=a+b%20c&s=%7e%41",
		"https://h.example/p?filter=%7B%22name%22%3A%22shoes%22%7D#a=%2Fb",
		"https://h.example/p?broken=%zz%4&half=%E2%82&twice=%252Fa",
		"https://h.example/100%25?a=100%25",
	} {
		if got := maskAddress(address); got != address {
			t.Errorf("%s\nbecame\n%s", address, got)
		}
	}
	for in, want := range map[string]string{
		"https://h.example/p?next=%2fcb%3faccess_token%3dDUMMYE1%26keep%3da+b&z=1":     "https://h.example/p?next=%2Fcb%3Faccess_token%3D" + Mask + "%26keep%3Da+b&z=1",
		"https://h.example/p?v=%7B%22password%22:%22DUMMYE2%22,%22a%22:%221%202%22%7D": "https://h.example/p?v=%7B%22password%22%3A%22" + Mask + "%22%2C%22a%22%3A%221%202%22%7D",
	} {
		if got := maskAddress(in); got != want {
			t.Errorf("%s\nbecame\n%s\nwant\n%s", in, got, want)
		}
	}
}

func TestAPartIsMaskedByAnyNameItGives(t *testing.T) {
	for header, held := range map[string]bool{
		`Content-Disposition: form-data; name="password"`:                          true,
		`Content-Disposition: form-data; name=password`:                            true,
		`content-disposition : FORM-DATA ;filename=a.txt; NAME = "password" `:      true,
		`Content-Disposition: form-data; name*=UTF-8'en'pass%77ord`:                true,
		`Content-Disposition: form-data; name="note"; name*=UTF-8''password`:       true,
		`Content-Disposition: form-data; name="note"; filename="a; name=password"`: false,
		`Content-Disposition: form-data; name=note`:                                false,
		`Content-Disposition: form-data; name*=UTF-8''note`:                        false,
	} {
		body := "--B\r\n" + header + "\r\nContent-Type: text/plain\r\n\r\nDUMMYPART\r\n--B--\r\n"
		masked := maskBodyText(body, "multipart/form-data; boundary=B")
		if want := strings.Replace(body, "DUMMYPART", Mask, 1); held && masked != want || !held && masked != body {
			t.Errorf("%s: masked %v, want %v:\n%s", header, masked != body, held, masked)
		}
	}
}

// Values inside values are each read once: four times the text costs about four times the work.
func TestMaskingEncodedValuesCostsInProportionToTheText(t *testing.T) {
	for _, lead := range []string{"?a=%2F", "&a=", "?a=%7B", ";a=%253D"} {
		cost := func(n int) time.Duration {
			text := "?z=%41" + strings.Repeat(lead, n)
			started := time.Now()
			_, _ = maskText(text), maskAddress(text)
			return time.Since(started)
		}
		cost(500) // warm
		small, large := cost(2500), cost(10000)
		if large > 8*small+40*time.Millisecond {
			t.Errorf("%s: four times the text took %v against %v", lead, large, small)
		}
	}
}
