package ai

import (
	"strings"
	"testing"
)

func TestApplyKnowledgePromptReplacesPlaceholder(t *testing.T) {
	passages := "【出处】D:\\docs\\合同规范.md（第 12-15 行）\n缺少盖章必须 REVIEW。"
	got := ApplyKnowledgePrompt("按审核要求判断。\n"+KnowledgePlaceholder, passages)
	if strings.Contains(got, KnowledgePlaceholder) {
		t.Fatalf("placeholder should be replaced: %s", got)
	}
	if !strings.Contains(got, "D:\\docs\\合同规范.md") || !strings.Contains(got, "缺少盖章必须 REVIEW") {
		t.Fatalf("knowledge passages missing: %s", got)
	}
}

func TestApplyKnowledgePromptAppendsWithoutPlaceholder(t *testing.T) {
	got := ApplyKnowledgePrompt("按审核要求判断。", "【出处】D:\\docs\\a.md（第 1-2 行）\n原文段落")
	if !strings.Contains(got, "【审核知识库】") || !strings.Contains(got, "原文段落") {
		t.Fatalf("knowledge passages were not appended: %s", got)
	}
}

func TestApplyKnowledgePromptWithoutKnowledge(t *testing.T) {
	got := ApplyKnowledgePrompt("按审核要求判断。\n"+KnowledgePlaceholder, "")
	if strings.Contains(got, KnowledgePlaceholder) {
		t.Fatalf("placeholder should not remain: %s", got)
	}
	if !strings.Contains(got, "未配置审核知识库") {
		t.Fatalf("missing empty-knowledge note: %s", got)
	}
	withoutPlaceholder := ApplyKnowledgePrompt("按审核要求判断。", "")
	if strings.Contains(withoutPlaceholder, "【审核知识库】") {
		t.Fatalf("empty knowledge should not be appended: %s", withoutPlaceholder)
	}
}
