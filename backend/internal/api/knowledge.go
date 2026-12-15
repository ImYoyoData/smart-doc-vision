package api

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"smartdoc-vision/backend/internal/sag"
)

const knowledgeMaxDirs = 20

type knowledgeDirItem struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Count  int    `json:"count"`
	Error  string `json:"error,omitempty"`
}

func (s *Server) knowledgeClient() *sag.Client {
	if s.sag != nil {
		return s.sag
	}
	return sag.NewClient()
}

func (s *Server) listKnowledgeDirs(c *gin.Context) {
	user := currentUser(c)
	if !s.hasPermission(user.Role, "audit:write") {
		forbidden(c, "当前角色无权查看知识库目录")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	roots, err := s.knowledgeClient().ListRoots(ctx)
	if err != nil {
		ok(c, gin.H{"available": false, "items": []knowledgeDirItem{}, "error": err.Error()})
		return
	}
	items := make([]knowledgeDirItem, 0, len(roots))
	for _, root := range roots {
		items = append(items, knowledgeDirItem{
			Path:   root.Path,
			Name:   root.Name,
			Status: root.Status,
			Count:  root.Count,
			Error:  root.Error,
		})
	}
	ok(c, gin.H{"available": true, "items": items})
}

func normalizeKnowledgeDirs(input []string) ([]string, error) {
	if len(input) > knowledgeMaxDirs {
		return nil, fmt.Errorf("单个审核配置最多选择 %d 个知识库目录", knowledgeMaxDirs)
	}
	dirs := make([]string, 0, len(input))
	seen := map[string]bool{}
	for _, raw := range input {
		dir := sag.NormalizePath(raw)
		if dir == "" {
			continue
		}
		if strings.ContainsAny(dir, "\x00\r\n") {
			return nil, fmt.Errorf("知识库目录路径不合法")
		}
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("知识库目录需为绝对路径：%s", dir)
		}
		if len([]rune(dir)) > 500 {
			return nil, fmt.Errorf("知识库目录路径过长")
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		dirs = append(dirs, dir)
	}
	return dirs, nil
}
