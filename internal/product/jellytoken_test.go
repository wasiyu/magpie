package product

import "testing"

// The switch is read once, at the build's start; each case sets it the way a
// packaging flag would.
func TestJellytokenSites(t *testing.T) {
	was := JellytokenEnv
	t.Cleanup(func() { JellytokenEnv = was })
	for _, tc := range []struct {
		env, login, api string
		pinned          bool
	}{
		{"production", "https://www.jellytoken.com", "https://aiservice.jellytoken.com/v1", false},
		{"staging", "https://jelly-pre.gamenow.club", "https://pre-aiservice.gamenow.club/v1", true},
	} {
		t.Run(tc.env, func(t *testing.T) {
			JellytokenEnv = tc.env
			site := Jellytoken()
			if site.Env != tc.env || site.Login != tc.login || site.API != tc.api || site.Pinned != tc.pinned {
				t.Fatalf("got %+v", site)
			}
		})
	}
}

// A production build's sign-in does not narrow a key: every protocol and
// endpoint a key entered by hand reaches stays reachable. Staging's does.
func TestJellytokenOnlyStagingPinsKeys(t *testing.T) {
	was := JellytokenEnv
	t.Cleanup(func() { JellytokenEnv = was })
	JellytokenEnv = "production"
	if site := Jellytoken(); site.Pinned {
		t.Fatal("a production key must reach the same endpoints as one entered by hand")
	}
	JellytokenEnv = "staging"
	if site := Jellytoken(); !site.Pinned || site.API != "https://pre-aiservice.gamenow.club/v1" {
		t.Fatal("a staging key belongs to the staging API")
	}
}

// A mistyped flag stops the build rather than shipping a sign-in that goes to
// the production website while the packager meant staging.
func TestJellytokenUnknownEnvironmentStops(t *testing.T) {
	was := JellytokenEnv
	t.Cleanup(func() { JellytokenEnv = was })
	JellytokenEnv = "beta"
	defer func() {
		if recover() == nil {
			t.Fatal("an unknown environment must stop rather than read as production")
		}
	}()
	Jellytoken()
}

func TestJellytokenAPIsNamesBothEnvironments(t *testing.T) {
	apis := JellytokenAPIs()
	if len(apis) != 2 || apis[0] != JellytokenAPI || apis[1] != jellytokenSites["staging"].API {
		t.Fatalf("got %v", apis)
	}
}
