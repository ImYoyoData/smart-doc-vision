package engine

import (
	"strings"
	"testing"

	"smartdoc-vision/backend/internal/ai"
	"smartdoc-vision/backend/internal/model"
)

func TestAuditKnowledgeDirsDecodesAndNormalizes(t *testing.T) {
	audit := model.Audit{KnowledgeDirs: model.JSONText(`["D:\\docs","D:\\docs\\",""]`)}
	dirs := auditKnowledgeDirs(audit)
	if len(dirs) != 1 {
		t.Fatalf("expected one normalized directory, got %+v", dirs)
	}
	if auditKnowledgeDirs(model.Audit{}) != nil {
		t.Fatal("audit without knowledge dirs should return nil")
	}
}

func TestBuildKnowledgeQueryUsesInputText(t *testing.T) {
	input := model.TaskInput{Media: []model.MediaItem{{Type: "text", Content: "合同缺少公章，金额 120 万元。"}}}
	audit := model.Audit{Name: "合同审核", ReviewPrompt: "按规则判断"}
	got := buildKnowledgeQuery(audit, input)
	if got != "合同缺少公章，金额 120 万元。" {
		t.Fatalf("unexpected query: %q", got)
	}
}

func TestBuildKnowledgeQueryFallsBackToAuditConfig(t *testing.T) {
	audit := model.Audit{
		Name:         "合同审核",
		Description:  "审核合同用印",
		ReviewPrompt: "判断用印是否合规\n" + ai.KnowledgePlaceholder,
	}
	got := buildKnowledgeQuery(audit, model.TaskInput{})
	for _, want := range []string{"合同审核", "审核合同用印", "判断用印是否合规"} {
		if !strings.Contains(got, want) {
			t.Fatalf("fallback query missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, ai.KnowledgePlaceholder) {
		t.Fatalf("placeholder should be stripped from query: %s", got)
	}
	if len([]rune(buildKnowledgeQuery(model.Audit{Name: strings.Repeat("长", 4000)}, model.TaskInput{}))) > 2000 {
		t.Fatal("query should be capped at 2000 runes")
	}
}
