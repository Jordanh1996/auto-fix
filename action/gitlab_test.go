package action

import (
	"testing"
)

func TestCanonicalizeComponentName(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"com.fasterxml.jackson.core:jackson-databind", "com.fasterxml.jackson.core:jackson-databind"},
		{"public:com.fasterxml.jackson.core:jackson-databind", "com.fasterxml.jackson.core:jackson-databind"},
		{"lodash", "lodash"},
	}
	for _, tc := range cases {
		if got := canonicalizeComponentName(tc.in); got != tc.want {
			t.Fatalf("canonicalizeComponentName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSplitProjectPath(t *testing.T) {
	owner, name := splitProjectPath("jfrog-shiftleft-group/autofix-scenario1-maven")
	if owner != "jfrog-shiftleft-group" || name != "autofix-scenario1-maven" {
		t.Fatalf("got %q %q", owner, name)
	}
	owner, name = splitProjectPath("group/sub/app")
	if owner != "group/sub" || name != "app" {
		t.Fatalf("got %q %q", owner, name)
	}
}

func TestGitlabAPIURLEscapesPath(t *testing.T) {
	u := gitlabAPIURL(PRConfig{
		GitLabHost:    "https://gitlab.com",
		GitLabProject: "jfrog-shiftleft-group/autofix-scenario1-maven",
	})
	want := "https://gitlab.com/api/v4/projects/jfrog-shiftleft-group%2Fautofix-scenario1-maven"
	if u != want {
		t.Fatalf("got %q want %q", u, want)
	}
}
