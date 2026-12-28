package filter

import (
	"encoding/json"
	"strings"
	"testing"
)

// split breaks a key in two lines as a shell allows.
func split(key string) string { return key[:len(key)/2] + "\\\n" + key[len(key)/2:] }

// escaped is the text as it travels inside a JSON string.
func escaped(text string) string {
	b, _ := json.Marshal(text)
	return string(b[1 : len(b)-1])
}

func TestHideKeys(t *testing.T) {
	// the keys are made here so that no scanner takes this file for a leak
	body := "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8"
	jwt := "eyJ" + "hbGciOiJIUzI1NiJ9.eyJ" + "zdWIiOiIxMjM0In0.dBjftJeZ4CVPmB92K27uhbUJU1p1r"
	pem := "-----BEGIN RSA " + "PRIVATE KEY-----\nMIIEowIBAAKCAQEA0Z3V\nq8Yb7Xc2\n-----END RSA " + "PRIVATE KEY-----"

	keys := []struct {
		name, text, key string
	}{
		{"pem", "cat <<EOF\n" + pem + "\nEOF", "MIIEowIBAAKCAQEA0Z3V"},
		{"pem in CRLF", strings.ReplaceAll(pem, "\n", "\r\n"), "q8Yb7Xc2"},
		{"pem without end", pem[:strings.Index(pem, "-----END")], "q8Yb7Xc2"},
		{"openai", "use sk-" + "proj-" + body + " here", body},
		{"anthropic", "sk-" + "ant-api03-" + body, body},
		{"github", "gh" + "p_" + body, body},
		{"github fine grained", "github_" + "pat_" + body, body},
		{"gitlab", "gl" + "pat-" + body, body},
		{"aws id", "id AKIA" + "IOSFODNN7EXAMPLE.", "IOSFODNN7EXAMPLE"},
		{"google", "AI" + "za" + body, body},
		{"slack", "xox" + "b-123456789012-" + body, body},
		{"stripe", "sk_" + "live_" + body, body},
		{"npm", "np" + "m_" + body, body},
		{"jwt", "cookie " + jwt, "dBjftJeZ4CVPmB92K27uhbUJU1p1r"},
		{"bearer", `curl -H "Authorization: Bearer ` + body + `" x`, body},
		{"bearer on the next line", "Authorization: Bearer\n  " + body, body},
		{"basic", "Authorization: Basic dXNlcjpodW50ZXIyMjI=", "dXNlcjpodW50ZXIyMjI"},
		{"url", "git clone https://ana:hunter22@example.com/r.git", "hunter22"},
		{"url of a database", "postgres://u:p4ss@db:5432/x", "p4ss"},
		{"env", "API_KEY=abcdefgh", "abcdefgh"},
		{"export", "export DB_PASSWORD='correct horse'", "correct horse"},
		{"aws secret", "AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG", "K7MDENG"},
		{"yaml", "password: hunter2", "hunter2"},
		{"yaml of letters", "  password: correcthorse\n", "correcthorse"},
		{"json", `{"client_secret": "zzz-yyy-xxx"}`, "zzz-yyy-xxx"},
		{"json on the next line", "{\"token\":\n  \"abcdefgh\"}", "abcdefgh"},
		{"code", `apiKey := "abcd1234efgh"`, "abcd1234efgh"},
		{"compared", `if token == "abcd1234efgh" {`, "abcd1234efgh"},
		{"option", "tool --password hunter22 -v", "hunter22"},
		{"option with equals", "tool --token=abcdefgh", "abcdefgh"},
		{"quote inside", `password="ab\"cdefgh"`, "cdefgh"},
	}
	for _, c := range keys {
		t.Run(c.name, func(t *testing.T) {
			forms := map[string]string{
				"as is":        c.text,
				"escaped":      escaped(c.text),
				"escaped line": escaped("x\n" + c.text + "\ny"),
				"twice":        escaped(escaped(c.text)),
			}
			if at := strings.Index(c.text, c.key); !strings.Contains(c.key, " ") {
				broken := c.text[:at] + split(c.key) + c.text[at+len(c.key):]
				forms["split"], forms["split and escaped"] = broken, escaped(broken)
			}
			for form, text := range forms {
				got, found := HideKeys(text, nil)
				left := strings.NewReplacer("\\\\\\n", "", "\\\n", "").Replace(got)
				if !found || strings.Contains(left, c.key) || strings.Contains(left, c.key[len(c.key)/2:]) {
					t.Errorf("%s: HideKeys(%q) = %q, %v", form, text, got, found)
				}
			}
		})
	}

	t.Run("known values", func(t *testing.T) {
		known := []string{"plain words of mine", `with"quote`, "", "ab"}
		for _, text := range []string{
			"say plain words of mine now",
			"say plain words\\\n of mine now",
			`with"quote`,
			escaped(`x with"quote`),
		} {
			got, found := HideKeys(text, known)
			if !found || strings.Contains(got, "of mine") || strings.Contains(got, "quote") {
				t.Errorf("HideKeys(%q) = %q, %v", text, got, found)
			}
		}
		if got, found := HideKeys("about a cab", known); found {
			t.Errorf("a short value hid %q", got)
		}
	})

	t.Run("keeps the rest", func(t *testing.T) {
		got, _ := HideKeys("a\nTOKEN=abc123\nb https://ana:hunter22@example.com/x", nil)
		want := "a\nTOKEN=[key hidden]\nb https://ana:[key hidden]@example.com/x"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if again, found := HideKeys(got, nil); found {
			t.Errorf("what is hidden was found again: %q", again)
		}
	})

	t.Run("not keys", func(t *testing.T) {
		for _, text := range []string{
			"token := next()",
			"token = p.next",
			"token := tok",
			"Token: token,",
			"token: string",
			"password: str",
			"f(token=token)",
			"echo $API_KEY",
			"API_KEY=$API_KEY",
			`TOKEN="${GITHUB_TOKEN}" make`,
			"TOKEN=$(cat file)",
			"password: ${{ secrets.PASSWORD }}",
			`apiKey := os.Getenv("API_KEY")`,
			`token = os.environ["TOKEN"]`,
			"const token = process.env.TOKEN",
			`{"apiKey": "API_KEY"}`,
			"API_KEY=",
			`password := ""`,
			"max_tokens: 4096",
			"token_count = 12",
			"next_token = 5",
			"PWD=/home/ana",
			`curl -H "Authorization: Bearer $TOKEN" x`,
			"it uses Bearer authentication with basic settings",
			"https://example.com:8080/a@b",
			"git@github.com:mananos/nxy.dev.git",
			"postgres://u:$PASS@db/x",
			"npm run task-runner-configuration-2",
			"sk-learn is not a key",
			"tool --token $TOKEN --password-file /etc/p",
			"-----BEGIN PUBLIC KEY-----",
		} {
			for _, form := range []string{text, escaped(text)} {
				if got, found := HideKeys(form, nil); found || got != form {
					t.Errorf("HideKeys(%q) = %q, %v", form, got, found)
				}
			}
		}
	})
}
