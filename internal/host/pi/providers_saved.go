package pi

import (
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/mananos/nxy.dev/v2/internal/platform"
)

// SignedBy is how a provider was found to be there.
type SignedBy int

const (
	SignedAccount SignedBy = iota // a saved account
	SignedKey                     // a saved key
	SignedEnv                     // a key of the environment
	SignedUnknown                 // only its program can tell
)

// SavedProvider is a provider as the files and the environment tell of it. No
// key nor account is in it.
type SavedProvider struct {
	ID string
	// Known says that ID is a name of Pi or of nxy, and not one of the person.
	Known bool
	By    SignedBy
}

// KeyVars are the variables of the environment that give Pi some provider.
func KeyVars() []string {
	var out []string
	for _, names := range keyVars {
		out = append(out, names...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// SavedProviders are the providers with an account or a key saved or in the
// environment, each once. It reads files: it does not open Pi nor run any
// program.
func SavedProviders() []SavedProvider {
	var out []SavedProvider
	add := func(id string, by SignedBy) {
		if slices.ContainsFunc(out, func(p SavedProvider) bool { return p.ID == id }) {
			return
		}
		_, ofPi := keyVars[id]
		_, ofNxy := providers[id]
		out = append(out, SavedProvider{ID: id, Known: ofPi || ofNxy, By: by})
	}
	dir := agentDir(nil)
	read := func(name string, into any) {
		if dir == "" {
			return
		}
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			_ = json.Unmarshal(data, into) // a field of another shape leaves the rest
		}
	}
	// only the type is taken: the account and the key are not read into anything
	var auth map[string]struct {
		Type string `json:"type"`
	}
	read("auth.json", &auth)
	for _, id := range slices.Sorted(maps.Keys(auth)) {
		by := SignedKey
		if auth[id].Type == "oauth" {
			by = SignedAccount
		}
		add(id, by)
	}
	var models struct {
		Providers map[string]map[string]json.RawMessage `json:"providers"`
	}
	read("models.json", &models)
	for _, id := range slices.Sorted(maps.Keys(models.Providers)) {
		if _, has := models.Providers[id]["apiKey"]; has {
			add(id, SignedKey)
		}
	}
	home, err := platform.UserDir()
	for _, id := range slices.Sorted(maps.Keys(providers)) {
		p := providers[id]
		if p.saved == nil || err != nil {
			continue
		}
		if _, missing := os.Stat(p.saved(home)); missing == nil {
			add(id, SignedAccount)
		} else if p.addon != nil {
			// on macOS the account is kept in the keychain
			if installed, _ := stateOf(*p.addon); installed {
				add(id, SignedUnknown)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(keyVars)) {
		if slices.ContainsFunc(keyVars[id], func(name string) bool {
			// Pi takes an access key of AWS only with its secret
			return os.Getenv(name) != "" && (name != "AWS_ACCESS_KEY_ID" || os.Getenv("AWS_SECRET_ACCESS_KEY") != "")
		}) {
			add(id, SignedEnv)
		}
	}
	if vertexDefault() {
		add("google-vertex", SignedAccount)
	}
	return out
}

// vertexDefault says if Pi reaches Vertex with the default credentials of
// Google Cloud, which also take a project and a location.
func vertexDefault() bool {
	if cmp.Or(os.Getenv("GOOGLE_CLOUD_PROJECT"), os.Getenv("GCLOUD_PROJECT")) == "" || os.Getenv("GOOGLE_CLOUD_LOCATION") == "" {
		return false
	}
	path := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		// there on every system, as Pi looks for it
		path = filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")
	}
	_, err := os.Stat(path)
	return err == nil
}
