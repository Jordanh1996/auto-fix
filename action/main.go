package action

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jfrog/auto-fix/action/packageupdaters"
	"github.com/jfrog/jfrog-cli-security/utils/techutils"
	"github.com/jfrog/jfrog-client-go/utils/log"
)

// initLogger sets the global JFrog logger level from the INPUT_LOG_LEVEL env var.
// Accepted values (case-insensitive): DEBUG, INFO, WARN, ERROR. Defaults to INFO.
// We pass os.Stdout explicitly so every level (including DEBUG) appears in the
// same stream that GitHub Actions captures and displays in the run log.
func initLogger() {
	rawLevel := os.Getenv("INPUT_LOG_LEVEL")
	level := log.INFO
	switch strings.ToUpper(rawLevel) {
	case "DEBUG":
		level = log.DEBUG
	case "WARN":
		level = log.WARN
	case "ERROR":
		level = log.ERROR
	}
	log.SetLogger(log.NewLogger(level, os.Stdout))
}

type Inputs struct {
	ComponentName   string
	AffectedVersion string
	FixVersion      string
	GitHubToken     string
	GitLabToken     string
	GitLabHost      string
	GitLabProject   string
	RepoOwner       string
	RepoName        string
	BranchName      string
	CommitHash      string
	WorkspaceDir    string
	LogLevel        string
}

func ReadInputs() (Inputs, error) {
	initLogger()

	branchName := firstNonEmpty(os.Getenv("INPUT_BRANCH_NAME"), os.Getenv("CI_DEFAULT_BRANCH"), "main")
	commitHash := firstNonEmpty(os.Getenv("INPUT_COMMIT_HASH"), os.Getenv("GITHUB_SHA"), os.Getenv("CI_COMMIT_SHA"))
	workspace := firstNonEmpty(os.Getenv("GITHUB_WORKSPACE"), os.Getenv("CI_PROJECT_DIR"))

	in := Inputs{
		ComponentName:   os.Getenv("INPUT_COMPONENT_NAME"),
		AffectedVersion: os.Getenv("INPUT_AFFECTED_VERSION"),
		FixVersion:      os.Getenv("INPUT_FIX_VERSION"),
		GitHubToken:     os.Getenv("INPUT_GITHUB_TOKEN"),
		GitLabToken:     firstNonEmpty(os.Getenv("INPUT_GITLAB_TOKEN"), os.Getenv("JF_GIT_TOKEN")),
		GitLabHost:      firstNonEmpty(os.Getenv("INPUT_GITLAB_HOST"), os.Getenv("CI_SERVER_URL"), "https://gitlab.com"),
		GitLabProject:   firstNonEmpty(os.Getenv("INPUT_GITLAB_PROJECT"), os.Getenv("CI_PROJECT_PATH")),
		BranchName:      branchName,
		CommitHash:      commitHash,
		WorkspaceDir:    workspace,
		LogLevel:        os.Getenv("INPUT_LOG_LEVEL"),
	}

	if repo := os.Getenv("GITHUB_REPOSITORY"); repo != "" {
		parts := strings.SplitN(repo, "/", 2)
		if len(parts) == 2 {
			in.RepoOwner = parts[0]
			in.RepoName = parts[1]
		}
	} else if in.GitLabProject != "" {
		in.RepoOwner, in.RepoName = splitProjectPath(in.GitLabProject)
	}

	if err := in.validate(); err != nil {
		return Inputs{}, err
	}
	return in, nil
}

func (in Inputs) validate() error {
	required := map[string]string{
		"component_name":   in.ComponentName,
		"affected_version": in.AffectedVersion,
		"fix_version":      in.FixVersion,
	}
	if in.GitLabToken == "" {
		required["github_token"] = in.GitHubToken
	}
	for name, val := range required {
		if val == "" {
			return fmt.Errorf("missing required input: %s", name)
		}
	}
	if in.GitLabToken != "" {
		if in.GitLabProject == "" && (in.RepoOwner == "" || in.RepoName == "") {
			return fmt.Errorf("could not determine GitLab project from CI_PROJECT_PATH")
		}
		return nil
	}
	if in.RepoOwner == "" || in.RepoName == "" {
		return fmt.Errorf("could not determine repository owner/name from GITHUB_REPOSITORY")
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func splitProjectPath(path string) (owner, name string) {
	i := strings.LastIndex(path, "/")
	if i <= 0 || i == len(path)-1 {
		return "", path
	}
	return path[:i], path[i+1:]
}

// canonicalizeComponentName maps an Xray/JPD Maven id
// ("public:groupId:artifactId") to the coordinates auto-fix looks up in the SBOM
// ("groupId:artifactId"). GitHub already sends the latter; local Create PR sends the former.
func canonicalizeComponentName(name string) string {
	parts := strings.Split(name, ":")
	if len(parts) == 3 {
		return parts[1] + ":" + parts[2]
	}
	return name
}

// Run is the main action logic.
func Run(ctx context.Context, in Inputs) error {
	in.ComponentName = canonicalizeComponentName(in.ComponentName)
	log.Debug(fmt.Sprintf("Log level: %s", in.LogLevel))
	log.Info(fmt.Sprintf("Starting auto-fix for component '%s' (%s → %s) in %s/%s",
		in.ComponentName, in.AffectedVersion, in.FixVersion, in.RepoOwner, in.RepoName))

	if in.WorkspaceDir != "" {
		log.Debug(fmt.Sprintf("Changing working directory to workspace: %s", in.WorkspaceDir))
		if err := os.Chdir(in.WorkspaceDir); err != nil {
			return fmt.Errorf("failed to chdir to workspace: %w", err)
		}
	}

	log.Info(fmt.Sprintf("Checking for a Dockerfile with base image '%s'...", in.ComponentName))
	dockerfilePaths, err := FindDockerfilePaths(in.WorkspaceDir, in.ComponentName)
	if err != nil {
		return err
	}

	var descriptorPaths []string
	var updater packageupdaters.PackageUpdater
	if len(dockerfilePaths) > 0 {
		log.Debug(fmt.Sprintf("Matched base image '%s' in %d Dockerfile(s): %v", in.ComponentName, len(dockerfilePaths), dockerfilePaths))
		descriptorPaths = dockerfilePaths
		updater = &packageupdaters.DockerPackageUpdater{}
	} else {
		log.Info(fmt.Sprintf("Scanning project to locate '%s@%s' in dependency tree...", in.ComponentName, in.AffectedVersion))
		descriptorPaths, err = FindDescriptorPaths(in.WorkspaceDir, in.ComponentName, in.AffectedVersion)
		if err != nil {
			return err
		}
		updater, err = newUpdater(in.ComponentName)
		if err != nil {
			return err
		}
	}
	log.Debug(fmt.Sprintf("Selected updater for component '%s'", in.ComponentName))

	details := &packageupdaters.FixDetails{
		ComponentName:   in.ComponentName,
		AffectedVersion: in.AffectedVersion,
		FixVersion:      in.FixVersion,
		DescriptorPaths: descriptorPaths,
	}

	log.Info(fmt.Sprintf("Updating '%s' from %s to %s in %d file(s): %v",
		in.ComponentName, in.AffectedVersion, in.FixVersion, len(descriptorPaths), descriptorPaths))
	if err = updater.UpdateDependency(details); err != nil {
		return fmt.Errorf("failed to update dependency: %w", err)
	}
	log.Info(fmt.Sprintf("Successfully updated '%s' to %s", in.ComponentName, in.FixVersion))

	prURL, err := CreateFix(ctx, PRConfig{
		Token:           in.GitHubToken,
		GitLabToken:     in.GitLabToken,
		GitLabHost:      in.GitLabHost,
		GitLabProject:   in.GitLabProject,
		Owner:           in.RepoOwner,
		Repo:            in.RepoName,
		BaseBranch:      in.BranchName,
		CommitHash:      in.CommitHash,
		ComponentName:   in.ComponentName,
		AffectedVersion: in.AffectedVersion,
		FixVersion:      in.FixVersion,
	})
	if err != nil {
		return err
	}

	log.Info(fmt.Sprintf("Pull request ready: %s", prURL))
	if out := os.Getenv("GITHUB_OUTPUT"); out != "" {
		_ = os.WriteFile(out, []byte("pr_url="+prURL+"\n"), 0644)
	}
	return nil
}

// newUpdater picks the right PackageUpdater based on the component name format.
// Maven uses "groupId:artifactId"; NPM packages never contain ":".
func newUpdater(componentName string) (packageupdaters.PackageUpdater, error) {
	tech := inferTechnology(componentName)
	log.Debug(fmt.Sprintf("Inferred technology '%s' from component name '%s'", tech, componentName))
	switch tech {
	case techutils.Maven:
		return &packageupdaters.MavenPackageUpdater{}, nil
	case techutils.Npm:
		return &packageupdaters.NpmPackageUpdater{}, nil
	default:
		return nil, fmt.Errorf("unsupported technology '%s' for component '%s'", tech, componentName)
	}
}

func inferTechnology(componentName string) techutils.Technology {
	if strings.Contains(componentName, ":") {
		return techutils.Maven
	}
	return techutils.Npm
}
