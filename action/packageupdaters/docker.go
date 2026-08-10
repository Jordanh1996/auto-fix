package packageupdaters

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jfrog/jfrog-client-go/utils/log"
)

var DockerFromLineRegex = regexp.MustCompile(`(?m)^(\s*FROM\s+(?:--platform=\S+\s+)?)([^\s:@]+)(:[^\s@]+|@\S+)?((?:\s+[Aa][Ss]\s+\S+)?\s*)$`)

type DockerPackageUpdater struct{}

func (d *DockerPackageUpdater) UpdateDependency(details *FixDetails) error {
	var succeeded int
	for _, path := range details.DescriptorPaths {
		if err := d.updateDockerfile(path, details.ComponentName, details.FixVersion); err != nil {
			log.Warn(fmt.Sprintf("Failed to fix '%s' in '%s': %v", details.ComponentName, path, err))
			continue
		}
		succeeded++
	}
	if succeeded == 0 {
		return fmt.Errorf("failed to update base image '%s' in any of the %d Dockerfile(s)", details.ComponentName, len(details.DescriptorPaths))
	}
	return nil
}

func (d *DockerPackageUpdater) updateDockerfile(path, imageName, fixVersion string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", path, err)
	}

	updated := false
	lines := strings.Split(string(content), "\n")
	for i, line := range lines {
		m := DockerFromLineRegex.FindStringSubmatch(line)
		if m == nil || NormalizeImageName(m[2]) != NormalizeImageName(imageName) {
			continue
		}
		lines[i] = m[1] + m[2] + ":" + fixVersion + m[4]
		updated = true
	}

	if !updated {
		return fmt.Errorf("base image '%s' not found in %s", imageName, path)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644)
}

func NormalizeImageName(name string) string {
	name = strings.TrimPrefix(name, "docker.io/")
	name = strings.TrimPrefix(name, "library/")
	return name
}
