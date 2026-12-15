package engine

import (
	"context"
	"fmt"
	"strings"

	"smartdoc-vision/backend/internal/ai"
	"smartdoc-vision/backend/internal/model"
	"smartdoc-vision/backend/internal/sag"
)

const knowledgeEmptyNote = "（知识库未检索到与本次待审内容相关的原文段落）"

func (e *Engine) knowledgeClient() *sag.Client {
	if e.sag != nil {
		return e.sag
	}
	return sag.NewClient()
}

func auditKnowledgeDirs(audit model.Audit) []string {
	var raw []string
	if err := model.DecodeJSON(audit.KnowledgeDirs, &raw); err != nil || len(raw) == 0 {
		return nil
	}
	dirs := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		dir := sag.NormalizePath(item)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	return dirs
}

// buildKnowledgeQuery turns the task's text into a complete SAG search
// question. Image-only tasks fall back to the audit configuration text because
// SAG indexes text sources and cannot read image content directly.
func buildKnowledgeQuery(audit model.Audit, input model.TaskInput) string {
	text := strings.TrimSpace(ai.CollectText(input))
	if text == "" {
		parts := make([]string, 0, 3)
		for _, value := range []string{audit.Name, audit.Description, audit.ReviewPrompt} {
			value = strings.TrimSpace(strings.ReplaceAll(value, ai.KnowledgePlaceholder, ""))
			if value != "" {
				parts = append(parts, value)
			}
		}
		text = strings.Join(parts, "\n")
	}
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > sag.MaxQueryRunes {
		text = string(runes[:sag.MaxQueryRunes])
	}
	return text
}

func (e *Engine) retrieveKnowledge(ctx context.Context, audit model.Audit, input model.TaskInput) (string, []sag.Citation, error) {
	dirs := auditKnowledgeDirs(audit)
	if len(dirs) == 0 {
		return "", nil, nil
	}
	query := buildKnowledgeQuery(audit, input)
	if query == "" {
		return "", nil, fmt.Errorf("无法构造知识库检索问题：待审核文本与审核要求均为空")
	}
	passages, err := e.knowledgeClient().Retrieve(ctx, dirs, query, sag.DefaultLimit)
	if err != nil {
		return "", nil, fmt.Errorf("知识库检索失败: %w", err)
	}
	if len(passages) == 0 {
		return knowledgeEmptyNote, nil, nil
	}
	formatted := sag.FormatPassages(passages)
	if formatted == "" {
		return knowledgeEmptyNote, nil, nil
	}
	return formatted, sag.Citations(passages), nil
}
