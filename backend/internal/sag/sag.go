package sag

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultLimit is the default number of passages requested per search.
	DefaultLimit = 5
	// MaxQueryRunes matches the SAG CLI semantic query limit.
	MaxQueryRunes = 2000
	// MaxPromptRunes caps how much retrieved source text is injected into a
	// model prompt.
	MaxPromptRunes = 30000

	searchTimeoutSeconds = "60"
)

// Root is one directory registered in the SAG knowledge base.
type Root struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Count  int    `json:"count"`
	Error  string `json:"error,omitempty"`
}

// Passage is one original source passage returned by SAG semantic search.
type Passage struct {
	Path         string `json:"path"`
	AbsolutePath string `json:"absolute_path"`
	StartLine    int    `json:"start_line"`
	EndLine      int    `json:"end_line"`
	Heading      string `json:"heading,omitempty"`
	Content      string `json:"content"`
}

// Citation is the source location of one retrieved passage.
type Citation struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Heading   string `json:"heading,omitempty"`
}

type commandRunner func(ctx context.Context, bin string, args []string) (stdout []byte, stderr []byte, err error)

// Client invokes the local SAG CLI. SAG_BIN overrides the default "sag" command.
type Client struct {
	bin string
	run commandRunner
}

// NewClient returns a client that runs the installed sag command.
func NewClient() *Client {
	return NewClientWithBin(os.Getenv("SAG_BIN"))
}

// NewClientWithBin returns a client using bin when non-empty, otherwise the
// SAG_BIN environment variable, otherwise the default "sag" command.
func NewClientWithBin(bin string) *Client {
	bin = strings.TrimSpace(bin)
	if bin == "" {
		bin = strings.TrimSpace(os.Getenv("SAG_BIN"))
	}
	if bin == "" {
		bin = "sag"
	}
	return &Client{bin: bin, run: execRunner}
}

func execRunner(ctx context.Context, bin string, args []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func (c *Client) execute(ctx context.Context, args ...string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runner := c.run
	if runner == nil {
		runner = execRunner
	}
	bin := strings.TrimSpace(c.bin)
	if bin == "" {
		bin = "sag"
	}
	stdout, stderr, err := runner(ctx, bin, args)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("sag 执行已超时或取消: %w", ctx.Err())
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("未找到 sag 命令，请安装 @zleap-ai/sag 或设置 SAG_BIN: %w", err)
		}
		message := strings.TrimSpace(string(stderr))
		if message == "" {
			message = strings.TrimSpace(string(stdout))
		}
		if message == "" {
			message = err.Error()
		}
		return nil, fmt.Errorf("sag 执行失败: %s", message)
	}
	return stdout, nil
}

// ListRoots returns every directory registered in the SAG knowledge base.
func (c *Client) ListRoots(ctx context.Context) ([]Root, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	stdout, err := c.execute(ctx, "list", "--json")
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return []Root{}, nil
	}
	var raw []struct {
		Path   string  `json:"path"`
		Name   string  `json:"name"`
		Status string  `json:"status"`
		Count  int     `json:"count"`
		Error  *string `json:"error"`
	}
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, fmt.Errorf("解析 sag 目录列表失败: %w", err)
	}
	roots := make([]Root, 0, len(raw))
	for _, item := range raw {
		root := Root{
			Path:   NormalizePath(item.Path),
			Name:   strings.TrimSpace(item.Name),
			Status: strings.ToLower(strings.TrimSpace(item.Status)),
			Count:  item.Count,
		}
		if item.Error != nil {
			root.Error = strings.TrimSpace(*item.Error)
		}
		roots = append(roots, root)
	}
	return roots, nil
}

type searchResponse struct {
	ProtocolVersion int       `json:"protocol_version"`
	Scope           any       `json:"scope"`
	Results         []Passage `json:"results"`
	Truncated       bool      `json:"truncated"`
}

// Search runs one SAG semantic search against exactly one indexed directory.
// The returned passages are original source text with file paths and line ranges.
func (c *Client) Search(ctx context.Context, dir, query string, limit int) ([]Passage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, fmt.Errorf("知识库目录不能为空")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("知识库检索问题不能为空")
	}
	if utf8.RuneCountInString(query) > MaxQueryRunes {
		query = string([]rune(query)[:MaxQueryRunes])
	}
	if limit < 1 || limit > 100 {
		limit = DefaultLimit
	}
	args := []string{"-m", strconv.Itoa(limit), "--json", "--timeout", searchTimeoutSeconds, "--", query, dir}
	stdout, err := c.execute(ctx, args...)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return []Passage{}, nil
	}
	var response searchResponse
	if err := json.Unmarshal(trimmed, &response); err != nil {
		return nil, fmt.Errorf("解析 sag 搜索结果失败: %w", err)
	}
	for index := range response.Results {
		passage := &response.Results[index]
		passage.AbsolutePath = NormalizePath(passage.AbsolutePath)
		if passage.AbsolutePath == "" {
			passage.AbsolutePath = NormalizePath(passage.Path)
		}
		passage.Path = filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(passage.Path), "./"))
		passage.Heading = strings.TrimSpace(passage.Heading)
	}
	if response.Results == nil {
		return []Passage{}, nil
	}
	return response.Results, nil
}

// Retrieve searches each selected directory separately (one directory per SAG
// call) and merges deduplicated passages round-robin, capped at limit.
func (c *Client) Retrieve(ctx context.Context, dirs []string, query string, limit int) ([]Passage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < 1 || limit > 100 {
		limit = DefaultLimit
	}
	normalized := normalizeDirs(dirs)
	if len(normalized) == 0 {
		return nil, nil
	}
	batches := make([][]Passage, 0, len(normalized))
	for _, dir := range normalized {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("sag 执行已超时或取消: %w", err)
		}
		passages, err := c.Search(ctx, dir, query, limit)
		if err != nil {
			return nil, err
		}
		batches = append(batches, passages)
	}
	seen := map[string]bool{}
	merged := make([]Passage, 0, limit)
	for index := 0; len(merged) < limit; index++ {
		progressed := false
		for _, batch := range batches {
			if index >= len(batch) {
				continue
			}
			progressed = true
			passage := batch[index]
			key := passageKey(passage)
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, passage)
			if len(merged) >= limit {
				break
			}
		}
		if !progressed {
			break
		}
	}
	return merged, nil
}

func normalizeDirs(dirs []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		dir = NormalizePath(dir)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		out = append(out, dir)
	}
	return out
}

func passageKey(passage Passage) string {
	path := passage.AbsolutePath
	if path == "" {
		path = passage.Path
	}
	return path + "|" + strconv.Itoa(passage.StartLine) + "|" + strconv.Itoa(passage.EndLine)
}

// NormalizePath removes the Windows extended-length prefix SAG reports and
// cleans separators while preserving the original absolute path. Windows-style
// paths are normalized identically on every OS so CLI output stays stable.
func NormalizePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.HasPrefix(value, `\\?\UNC\`) {
		value = `\\` + strings.TrimPrefix(value, `\\?\UNC\`)
	} else if strings.HasPrefix(value, `\\?\`) {
		value = strings.TrimPrefix(value, `\\?\`)
	}
	if isWindowsPath(value) {
		return cleanWindowsPath(value)
	}
	return filepath.Clean(value)
}

func isWindowsPath(value string) bool {
	if strings.HasPrefix(value, `\\`) {
		return true
	}
	if len(value) >= 2 && value[1] == ':' {
		first := value[0]
		return (first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z')
	}
	return false
}

func cleanWindowsPath(value string) string {
	value = strings.ReplaceAll(value, "/", `\`)
	unc := strings.HasPrefix(value, `\\`)
	rest := value
	if unc {
		rest = strings.TrimLeft(value, `\`)
	}
	parts := strings.Split(rest, `\`)
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." && len(cleaned) > 0 {
			last := cleaned[len(cleaned)-1]
			isDriveRoot := len(cleaned) == 1 && len(last) == 2 && last[1] == ':'
			if !isDriveRoot && last != ".." {
				cleaned = cleaned[:len(cleaned)-1]
				continue
			}
		}
		cleaned = append(cleaned, part)
	}
	if unc {
		return `\\` + strings.Join(cleaned, `\`)
	}
	if len(cleaned) == 1 && len(cleaned[0]) == 2 && cleaned[0][1] == ':' {
		return cleaned[0] + `\`
	}
	return strings.Join(cleaned, `\`)
}

// Citations extracts source locations for every non-empty passage.
func Citations(passages []Passage) []Citation {
	citations := make([]Citation, 0, len(passages))
	seen := map[string]bool{}
	for _, passage := range passages {
		if strings.TrimSpace(passage.Content) == "" {
			continue
		}
		path := passage.AbsolutePath
		if path == "" {
			path = passage.Path
		}
		path = NormalizePath(path)
		if path == "" {
			continue
		}
		key := path + "|" + strconv.Itoa(passage.StartLine) + "|" + strconv.Itoa(passage.EndLine) + "|" + passage.Heading
		if seen[key] {
			continue
		}
		seen[key] = true
		citations = append(citations, Citation{
			Path:      path,
			StartLine: passage.StartLine,
			EndLine:   passage.EndLine,
			Heading:   passage.Heading,
		})
	}
	return citations
}

// FormatPassages renders original passages with file path, line range and
// heading so a review model can cite the source. Output is capped at
// MaxPromptRunes.
func FormatPassages(passages []Passage) string {
	parts := make([]string, 0, len(passages))
	used := 0
	truncated := false
	for _, passage := range passages {
		content := strings.TrimSpace(passage.Content)
		if content == "" {
			continue
		}
		path := passage.AbsolutePath
		if path == "" {
			path = passage.Path
		}
		path = NormalizePath(path)
		if path == "" {
			path = "未知来源"
		}
		lineRange := fmt.Sprintf("第 %d 行", passage.StartLine)
		if passage.EndLine > passage.StartLine {
			lineRange = fmt.Sprintf("第 %d-%d 行", passage.StartLine, passage.EndLine)
		}
		location := fmt.Sprintf("【出处】%s（%s）", path, lineRange)
		if heading := strings.TrimSpace(passage.Heading); heading != "" {
			location += " · " + heading
		}
		block := location + "\n" + content
		count := utf8.RuneCountInString(block)
		if used+count > MaxPromptRunes {
			remaining := MaxPromptRunes - used
			if remaining <= 64 {
				truncated = true
				break
			}
			runes := []rune(block)
			block = string(runes[:remaining-20]) + "\n…（知识库原文已截断）"
			parts = append(parts, block)
			truncated = true
			break
		}
		parts = append(parts, block)
		used += count
		if len(parts) > 1 {
			used += 2
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if truncated && !strings.HasSuffix(parts[len(parts)-1], "…（知识库原文已截断）") {
		parts = append(parts, "…（知识库原文已截断）")
	}
	return strings.Join(parts, "\n\n")
}
