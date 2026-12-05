package product

import "fmt"

// JellytokenEnv is the Jellytoken environment a Jellytool build signs in to:
// "production", the default, or "staging", for the team's own test builds.
// The packagers set it at link time with their --jellytoken-env:
//
//	-X github.com/yetone/magpie/internal/product.JellytokenEnv=staging
//
// It is a var only because -X can't set a constant; nothing changes it at
// run time. A build that says anything else stops at start (Jellytoken), so a
// mistyped flag never ships as a quiet production build.
var JellytokenEnv = "production"

// JellytokenAPI is Jellytoken's production model API: the default for a key
// entered by hand, in every build.
const JellytokenAPI = "https://aiservice.jellytoken.com/v1"

// JellytokenSite is where a build's browser sign-in goes, and what a key it
// brings back may reach.
type JellytokenSite struct {
	// Env is JellytokenEnv: "production" or "staging".
	Env string
	// Login is the website the sign-in opens (its /connect/jellytool page).
	// The key comes back in a form that page posts, so the callback accepts
	// this exact origin and no other.
	Login string
	// API is the model API a signed-in key is saved for.
	API string
	// Pinned: a signed-in key works only at API, with text models only, so
	// the plugin keeps it there. Staging keys are; production keys reach
	// every protocol and endpoint a key entered by hand does.
	Pinned bool
	// ModelConfig is the published model recommendation table (version 3
	// JSON) Get started's model step reads, so the table changes without a
	// release. Staging reads its own copy (model-recommendations-pre.json),
	// so a table can be tried there first.
	ModelConfig string
}

// A Jellytool build checks its environment as it starts, not at its first
// sign-in.
func init() {
	if Jellytool {
		Jellytoken()
	}
}

// jellytoolRelease is the public OSS folder Jellytool's update feed and
// installers are published in.
const jellytoolRelease = "https://yj-airt-prod.oss-cn-shanghai.aliyuncs.com/jellytool"

var jellytokenSites = map[string]JellytokenSite{
	// jellytoken.com answers 301 to www and drops the path, so the page, and
	// the Origin its form posts with, is always www.
	"production": {Env: "production", Login: "https://www.jellytoken.com", API: JellytokenAPI, ModelConfig: jellytoolRelease + "/model-recommendations.json"},
	"staging":    {Env: "staging", Login: "https://jelly-pre.gamenow.club", API: "https://pre-aiservice.gamenow.club/v1", Pinned: true, ModelConfig: jellytoolRelease + "/model-recommendations-pre.json"},
}

// Jellytoken is this build's site. It panics on a JellytokenEnv it doesn't
// know: that is a packaging mistake, and guessing an environment would send
// a user's sign-in to the wrong website.
func Jellytoken() JellytokenSite {
	site, ok := jellytokenSites[JellytokenEnv]
	if !ok {
		panic(fmt.Sprintf("unknown Jellytoken environment %q (want production or staging)", JellytokenEnv))
	}
	return site
}

// JellytokenAPIs are the model APIs a sign-in in any environment saves a key
// for. A record left by another environment's build (a tester's staging key
// in a production build, or the reverse) can be replaced by signing in again.
func JellytokenAPIs() []string {
	return []string{jellytokenSites["production"].API, jellytokenSites["staging"].API}
}
