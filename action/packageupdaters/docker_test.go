package packageupdaters

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDockerPackageUpdater_UpdateDependency(t *testing.T) {
	tests := []struct {
		name       string
		dockerfile string
		imageName  string
		fixVersion string
		wantErr    bool
		wantLine   string
	}{
		{
			name:       "simple tag bump",
			dockerfile: "FROM node:14\nWORKDIR /app\n",
			imageName:  "node",
			fixVersion: "20",
			wantLine:   "FROM node:20",
		},
		{
			name:       "docker.io prefix normalized",
			dockerfile: "FROM docker.io/library/node:14\n",
			imageName:  "node",
			fixVersion: "20",
			wantLine:   "FROM docker.io/library/node:20",
		},
		{
			name:       "preserves AS stage alias",
			dockerfile: "FROM node:14 AS build\n",
			imageName:  "node",
			fixVersion: "20",
			wantLine:   "FROM node:20 AS build",
		},
		{
			name:       "preserves platform flag",
			dockerfile: "FROM --platform=linux/amd64 node:14\n",
			imageName:  "node",
			fixVersion: "20",
			wantLine:   "FROM --platform=linux/amd64 node:20",
		},
		{
			name:       "no matching image",
			dockerfile: "FROM ubuntu:18.04\n",
			imageName:  "node",
			fixVersion: "20",
			wantErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "Dockerfile")
			if err := os.WriteFile(path, []byte(tt.dockerfile), 0644); err != nil {
				t.Fatalf("failed to write test Dockerfile: %v", err)
			}

			updater := &DockerPackageUpdater{}
			err := updater.UpdateDependency(&FixDetails{
				ComponentName:   tt.imageName,
				FixVersion:      tt.fixVersion,
				DescriptorPaths: []string{path},
			})

			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("failed to read updated Dockerfile: %v", err)
			}
			if !contains(string(content), tt.wantLine) {
				t.Errorf("expected updated Dockerfile to contain %q, got:\n%s", tt.wantLine, content)
			}
		})
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (haystack == needle || len(needle) == 0 ||
		(len(haystack) > 0 && indexOf(haystack, needle) >= 0))
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
