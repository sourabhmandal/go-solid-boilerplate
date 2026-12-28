package cloudformation

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestReadOnlyRoleTemplate(t *testing.T) {
	raw, err := os.ReadFile("kumolens-readonly-role.yaml")
	if err != nil {
		t.Fatalf("read template: %v", err)
	}
	content := string(raw)

	requiredSubstrings := []string{
		"RoleName: KumoLensReadOnly",
		"__KUMOLENS_SCANNER_PRINCIPAL_ARN__",
		"arn:aws:iam::aws:policy/job-function/ViewOnlyAccess",
		"sts:ExternalId",
		"!Ref ExternalId",
		"MaxSessionDuration: 3600",
	}
	for _, want := range requiredSubstrings {
		if !strings.Contains(content, want) {
			t.Errorf("template missing required substring %q", want)
		}
	}

	// Verify ExternalId parameter block has no Default.
	extBlock := extractExternalIDParamBlock(t, content)
	if regexp.MustCompile(`(?m)^\s*Default\s*:`).MatchString(extBlock) {
		t.Errorf("ExternalId parameter block must not define Default:\n%s", extBlock)
	}

	// Verify exactly one AWS::IAM::Role resource and no other AWS:: resource types.
	typeLines := regexp.MustCompile(`(?m)^\s*Type:\s*(AWS::\S+)\s*$`).FindAllStringSubmatch(content, -1)
	if len(typeLines) != 1 {
		t.Fatalf("expected exactly 1 AWS:: resource Type line, got %d (%v)", len(typeLines), typeLines)
	}
	if typeLines[0][1] != "AWS::IAM::Role" {
		t.Errorf("expected resource Type AWS::IAM::Role, got %q", typeLines[0][1])
	}

	// Verify Outputs section with RoleArn exists.
	outputsIdx := strings.Index(content, "\nOutputs:")
	if outputsIdx == -1 && !strings.HasPrefix(content, "Outputs:") {
		t.Errorf("template missing Outputs section")
	} else {
		outputsSection := content
		if outputsIdx != -1 {
			outputsSection = content[outputsIdx:]
		}
		if !regexp.MustCompile(`(?m)^\s+RoleArn\s*:`).MatchString(outputsSection) {
			t.Errorf("Outputs section missing RoleArn")
		}
	}

	// Verify forbidden data-plane, write, or wildcard actions are absent.
	forbiddenSubstrings := []string{
		"s3:GetObject",
		"secretsmanager:GetSecretValue",
		"dynamodb:GetItem",
		"dynamodb:Query",
		"dynamodb:Scan",
		"ssm:GetParameter",
		"kms:Decrypt",
		":Create",
		":Put",
		":Delete",
		":Update",
	}
	for _, forbidden := range forbiddenSubstrings {
		if strings.Contains(content, forbidden) {
			t.Errorf("template contains forbidden substring %q", forbidden)
		}
	}

	wildcardActionRe := regexp.MustCompile(`(?m)^\s*Action:\s*["']\*["']\s*$`)
	if wildcardActionRe.MatchString(content) {
		t.Errorf("template must not contain wildcard Action: \"*\" or Action: '*'")
	}
}

func extractExternalIDParamBlock(t *testing.T, content string) string {
	t.Helper()
	lines := strings.Split(content, "\n")
	start := -1
	paramIndent := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "ExternalId:" {
			start = i
			paramIndent = len(line) - len(strings.TrimLeft(line, " "))
			break
		}
	}
	if start == -1 {
		t.Fatalf("template missing ExternalId parameter block")
	}

	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent <= paramIndent {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}
