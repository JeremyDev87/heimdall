package heimdallassets_test

import (
	"os"
	"os/exec"
	"path/filepath"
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
	Uses  string            `yaml:"uses"`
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
	for _, name := range []string{"INPUT_MANIFEST", "GITHUB_ACTION_PATH", "GITHUB_WORKSPACE", "RUNNER_TEMP", "RUNNER_OS", "RUNNER_ARCH"} {
		if step.Env[name] == "" {
			t.Fatalf("action step does not pass %s through env", name)
		}
	}
}

func TestCompositeActionPinsReleaseAndExposesOnlyContractInputs(t *testing.T) {
	raw, err := os.ReadFile("scripts/run-action.sh")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, marker := range []string{
		"RELEASE_VERSION='0.1.1'",
		"RELEASE_COMMIT='de23765d85868d87c3a5ba9d45fe2cf8b59b6018'",
		"79aa123bc15833c3a7d65578f35420980d4e2f8e8516d10dccc96ca26da74b4c",
		"a3050571cd3c0f313b15649a291f495017c94c4eb351f3e164d6edeb661864b9",
		"https://github.com/JeremyDev87/heimdall/releases/download/v${RELEASE_VERSION}/",
		"ACTION_ERROR",
		"exit \"$verdict\"",
	} {
		if !strings.Contains(text, marker) {
			t.Errorf("run-action.sh missing contract marker %q", marker)
		}
	}
	for _, forbidden := range []string{"INPUT_URL", "INPUT_VERSION", "INPUT_REPOSITORY", "INPUT_COMMAND", "INPUT_OUTPUT"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("run-action.sh exposes forbidden input %q", forbidden)
		}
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
