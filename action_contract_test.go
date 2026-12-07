package heimdallassets_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type actionInput struct {
	Required bool   `yaml:"required"`
	Default  string `yaml:"default"`
}

type actionOutput struct {
	Description string `yaml:"description"`
	Value       string `yaml:"value"`
}

type actionStep struct {
	ID    string            `yaml:"id"`
	Shell string            `yaml:"shell"`
	Run   string            `yaml:"run"`
	Env   map[string]string `yaml:"env"`
}

type actionMetadata struct {
	Inputs  map[string]actionInput  `yaml:"inputs"`
	Outputs map[string]actionOutput `yaml:"outputs"`
	Runs    struct {
		Using string       `yaml:"using"`
		Steps []actionStep `yaml:"steps"`
	} `yaml:"runs"`
}

func TestCompositeActionContract(t *testing.T) {
	raw, err := os.ReadFile("action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var metadata actionMetadata
	if err := yaml.Unmarshal(raw, &metadata); err != nil {
		t.Fatalf("parse action metadata: %v", err)
	}
	if metadata.Runs.Using != "composite" || len(metadata.Runs.Steps) != 1 {
		t.Fatalf("unexpected composite action runtime: %#v", metadata.Runs)
	}
	if !slices.Equal(sortedKeys(metadata.Inputs), []string{"manifest"}) {
		t.Fatalf("inputs=%v, want only manifest", sortedKeys(metadata.Inputs))
	}
	if metadata.Inputs["manifest"].Required || metadata.Inputs["manifest"].Default != ".heimdall-eval.yaml" {
		t.Fatalf("manifest input is not optional with the fixed default: %#v", metadata.Inputs["manifest"])
	}
	expectedOutputs := []string{"artifacts-dir", "binary-commit", "binary-path", "binary-version", "evidence-digest", "exit-code", "report-digest", "state"}
	if !slices.Equal(sortedKeys(metadata.Outputs), expectedOutputs) {
		t.Fatalf("outputs=%v, want %v", sortedKeys(metadata.Outputs), expectedOutputs)
	}
	descriptionMarkers := map[string][]string{
		"artifacts-dir":   {"runner_temp", "empty or incomplete", "early blocked"},
		"evidence-digest": {"evidence.json", "semantic_digest", "empty"},
		"report-digest":   {"report.json", "semantic_digest", "empty"},
	}
	for output, markers := range descriptionMarkers {
		description := strings.ToLower(metadata.Outputs[output].Description)
		for _, marker := range markers {
			if !strings.Contains(description, marker) {
				t.Errorf("%s description %q does not explain %q", output, metadata.Outputs[output].Description, marker)
			}
		}
	}
	for output, forbiddenMarkers := range map[string][]string{
		"evidence-digest": {"report output", "report.json"},
		"report-digest":   {"evidence.json"},
	} {
		description := strings.ToLower(metadata.Outputs[output].Description)
		for _, marker := range forbiddenMarkers {
			if strings.Contains(description, marker) {
				t.Errorf("%s description incorrectly attributes the value via %q: %q", output, marker, metadata.Outputs[output].Description)
			}
		}
	}
	step := metadata.Runs.Steps[0]
	if step.ID != "evaluate" || step.Shell != "bash" || !strings.Contains(step.Run, "run-action.sh") {
		t.Fatalf("unexpected action step: %#v", step)
	}
	for _, name := range []string{"INPUT_MANIFEST", "ACTION_RELEASE_REF", "HEIMDALL_METADATA_TOKEN", "GITHUB_ACTION_PATH", "GITHUB_WORKSPACE", "RUNNER_TEMP", "RUNNER_OS", "RUNNER_ARCH"} {
		if step.Env[name] == "" {
			t.Fatalf("action step does not pass %s through env", name)
		}
	}
}

func TestCompositeActionRejectsUnverifiedRelease(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("release verification requires jq")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("scripts/run-action.sh")
	if err != nil {
		t.Fatal(err)
	}
	pin := regexp.MustCompile(`(?m)^RELEASE_TAG='(v[0-9]+\.[0-9]+\.[0-9]+)'$`).FindStringSubmatch(string(raw))
	if len(pin) != 2 {
		t.Fatal("missing exact release tag")
	}
	tag := pin[1]
	asset := fmt.Sprintf(`{"name":"heimdall_%s_linux_amd64.tar.gz","state":"uploaded","digest":"sha256:%s"}`, tag[1:], strings.Repeat("a", 64))
	release := fmt.Sprintf(`{"tag_name":%q,"immutable":true,"draft":false,"prerelease":false,"assets":[%s]}`, tag, asset)
	ref := fmt.Sprintf(`{"ref":"refs/tags/%s","object":{"type":"commit","sha":"%s"}}`, tag, strings.Repeat("b", 40))
	metadataError := "cannot verify immutable release metadata"
	for _, tt := range []struct {
		name, release, ref, actionRef, message string
		authenticated, missingJQ               bool
	}{
		{name: "malformed metadata", release: "{", message: metadataError},
		{name: "multiple responses", release: release + "\n" + release, message: metadataError},
		{name: "mutable release", release: strings.Replace(release, `"immutable":true`, `"immutable":false`, 1), message: metadataError},
		{name: "wrong release tag", release: strings.Replace(release, tag, "v9.9.9", 1), message: metadataError},
		{name: "draft", release: strings.Replace(release, `"draft":false`, `"draft":true`, 1), message: metadataError},
		{name: "missing asset", release: strings.Replace(release, asset, "", 1), message: metadataError},
		{name: "duplicate asset", release: strings.Replace(release, asset, asset+","+asset, 1), message: metadataError},
		{name: "invalid digest", release: strings.Replace(release, strings.Repeat("a", 64), "bad", 1), message: metadataError},
		{name: "rate limit", release: "http-429", message: metadataError},
		{name: "wrong Git ref", release: release, ref: strings.Replace(ref, tag, "v9.9.9", 1), message: "cannot verify the commit"},
		{name: "wrong consumer commit", release: release, ref: ref, actionRef: strings.Repeat("c", 40), message: "Action ref must be"},
		{name: "corrupted download with metadata authentication", release: release, ref: ref, actionRef: tag, message: "downloaded release checksum mismatch", authenticated: true},
		{name: "missing jq", missingJQ: true, message: "jq is required"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			curl := `#!/bin/bash
[[ -z "${HEIMDALL_METADATA_TOKEN+x}${release_metadata_token+x}" && "$*" != *fixture-token* ]] || exit 92
if [[ "$MOCK_AUTH" == true && "${@: -1}" == https://api.github.com/* ]]; then
  [[ " $* " == *" --header @- "* ]] && IFS= read -r header && [[ "$header" == 'Authorization: Bearer fixture-token' ]] || exit 92
elif [[ " $* " == *" --header "* ]]; then exit 92
fi
case "${@: -1}" in
  https://api.github.com/repos/JeremyDev87/heimdall/releases/tags/*)
    [[ "$MOCK_RELEASE" != http-429 ]] || { printf 'HTTP 429\n' >&2; exit 22; }
    printf '%s' "$MOCK_RELEASE" ;;
  https://api.github.com/repos/JeremyDev87/heimdall/git/ref/tags/*) printf '%s' "$MOCK_REF" ;;
  https://github.com/JeremyDev87/heimdall/releases/download/*) printf 'corrupted bytes' > "${@: -2:1}" ;;
  *) exit 99 ;;
esac
`
			for name, content := range map[string]string{"curl": curl, "tar": "#!/bin/bash\nprintf called > \"$TAR_MARKER\"\nexit 99\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			path := dir + string(os.PathListSeparator) + os.Getenv("PATH")
			if tt.missingJQ {
				path = dir
				for _, name := range []string{"basename", "dirname"} {
					src, err := exec.LookPath(name)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(src, filepath.Join(dir, name)); err != nil {
						t.Fatal(err)
					}
				}
			}
			workspace, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			outputPath, tarMarker := filepath.Join(dir, "outputs"), filepath.Join(dir, "tar-called")
			cmd := exec.Command(bash, "scripts/run-action.sh")
			if tt.authenticated {
				cmd = exec.Command(bash, "-c", `{ unset HEIMDALL_METADATA_TOKEN; exec bash scripts/run-action.sh --metadata-token-fd; } 3<<< "$HEIMDALL_METADATA_TOKEN"`)
			}
			cmd.Env = append(os.Environ(), "PATH="+path, "GITHUB_WORKSPACE="+workspace,
				"RUNNER_TEMP="+dir, "GITHUB_OUTPUT="+outputPath, "RUNNER_OS=Linux", "RUNNER_ARCH=X64",
				"INPUT_MANIFEST=fixtures/pass/eval.yaml", "ACTION_RELEASE_REF="+tt.actionRef, "HEIMDALL_METADATA_TOKEN=fixture-token",
				"MOCK_RELEASE="+tt.release, "MOCK_REF="+tt.ref, "TAR_MARKER="+tarMarker, fmt.Sprintf("MOCK_AUTH=%t", tt.authenticated))
			output, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 125 || !strings.Contains(string(output), tt.message) {
				t.Fatalf("want exit 125 with %q; got %v\n%s", tt.message, err, output)
			}
			outputs, err := os.ReadFile(outputPath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(outputs), "state=ACTION_ERROR\nexit-code=125\n") {
				t.Fatalf("unexpected action outputs: %s", outputs)
			}
			if _, err := os.Stat(tarMarker); !os.IsNotExist(err) {
				t.Fatalf("tar must not run for unverified inputs; stat error: %v", err)
			}
		})
	}
}

func TestCompositeActionExtractsEvidenceSemanticDigest(t *testing.T) {
	raw, err := os.ReadFile("scripts/run-action.sh")
	if err != nil {
		t.Fatal(err)
	}
	var assignments []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "evidence_digest=") {
			assignments = append(assignments, line)
		}
	}
	if len(assignments) != 1 {
		t.Fatalf("evidence-digest assignments=%d, want exactly 1", len(assignments))
	}

	artifactsDir := t.TempDir()
	evidence := []byte("{\n  \"policy\": {\n    \"digest\": \"policy-digest\"\n  },\n  \"semantic_digest\": \"evidence-semantic-digest\"\n}\n")
	if err := os.WriteFile(filepath.Join(artifactsDir, "evidence.json"), evidence, 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", "-c", assignments[0]+"\nprintf '%s' \"$evidence_digest\"")
	command.Env = append(os.Environ(), "artifacts_dir="+artifactsDir)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("run evidence-digest extraction: %v: %s", err, output)
	}
	if string(output) != "evidence-semantic-digest" {
		t.Fatalf("evidence-digest=%q, want top-level semantic digest", output)
	}
}

func TestCompositeConsumerLaneUsesLocalActionWithoutGoSetup(t *testing.T) {
	raw, err := os.ReadFile(".github/workflows/action.yml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "uses: ./") {
		t.Fatal("consumer lane does not exercise uses: ./")
	}
	if strings.Contains(text, "setup-go") || strings.Contains(text, "go test") || strings.Contains(text, "go build") {
		t.Fatal("consumer lane installs or invokes the Go toolchain")
	}
	for _, marker := range []string{"fixtures/pass/eval.yaml", "fixtures/forbidden-write/eval.yaml", "fixtures/false-pass/eval.yaml", "fixtures/blocked/eval.yaml", "continue-on-error: true"} {
		if !strings.Contains(text, marker) {
			t.Errorf("consumer lane missing %q", marker)
		}
	}
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
