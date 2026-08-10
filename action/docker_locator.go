package action

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jfrog/auto-fix/action/packageupdaters"
)

var dockerfileNamePattern = regexp.MustCompile(`(?i)^(Dockerfile(\..+)?|.+\.dockerfile)$`)

// FindDockerfilePaths walks workspaceDir for Dockerfiles containing a FROM line whose
// base image matches imageName, returning only the paths where a match was found.
func FindDockerfilePaths(workspaceDir, imageName string) ([]string, error) {
	root := workspaceDir
	if root == "" {
		root = "."
	}

	var matches []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !dockerfileNamePattern.MatchString(d.Name()) {
			return nil
		}
		if dockerfileHasFromImage(path, imageName) {
			abs, absErr := filepath.Abs(path)
			if absErr != nil {
				return absErr
			}
			matches = append(matches, abs)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return matches, nil
}

func dockerfileHasFromImage(path, imageName string) bool {
	content, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(content), "\n") {
		m := packageupdaters.DockerFromLineRegex.FindStringSubmatch(line)
		if m != nil && packageupdaters.NormalizeImageName(m[2]) == packageupdaters.NormalizeImageName(imageName) {
			return true
		}
	}
	return false
}
