package sag

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestNormalizePath(t *testing.T) {
	cases := map[string]string{
		`\\?\D:\MyCode\golang\App\smart-doc-vision`: `D:\MyCode\golang\App\smart-doc-vision`,
		`\\?\UNC\server\share\docs`:                 `\\server\share\docs`,
		`  D:\MyCode\docs\  `:                       `D:\MyCode\docs`,
		``:                                          ``,
	}
	for input, want := range cases {
		if got := NormalizePath(input); got != want {
			t.Fatalf("NormalizePath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestClientListRoots(t *testing.T) {
	client := &Client{
		bin: "sag",
		run: func(_ context.Context, bin string, args []string) ([]byte, []byte, error) {
			if bin != "sag" || strings.Join(args, " ") != "list --json" {
				t.Fatalf("unexpected command: %s %v", bin, args)
			}
			return []byte(`[{"path":"\\\\?\\D:\\docs","name":"docs","status":"ready","count":12,"error":null},{"path":"\\\\?\\D:\\bad","name":"bad","status":"error","count":0,"error":"boom"}]`), nil, nil
		},
	}
	roots, err := client.ListRoots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 2 {
		t.Fatalf("unexpected roots: %+v", roots)
	}
	if roots[0].Path != `D:\docs` || roots[0].Status != "ready" || roots[0].Count != 12 || roots[0].Error != "" {
		t.Fatalf("unexpected first root: %+v", roots[0])
	}
	if roots[1].Status != "error" || roots[1].Error != "boom" {
		t.Fatalf("unexpected second root: %+v", roots[1])
	}
}

func TestClientSearchReturnsOriginalPassages(t *testing.T) {
	var gotArgs []string
	client := &Client{
		bin: "sag",
		run: func(_ context.Context, _ string, args []string) ([]byte, []byte, error) {
			gotArgs = append([]string(nil), args...)
			response := searchResponse{
				ProtocolVersion: 2,
				Results: []Passage{{
					Path:         "./docs/JEV.md",
					AbsolutePath: `\\?\D:\docs\docs\JEV.md`,
					StartLine:    12,
					EndLine:      18,
					Heading:      "接入信息",
					Content:      "POST https://api.typesafe.ai/v1/systemone",
				}},
			}
			raw, _ := json.Marshal(response)
			return raw, nil, nil
		},
	}
	passages, err := client.Search(context.Background(), `D:\docs`, "JEV 接口地址是什么？", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotArgs) != 8 || gotArgs[0] != "-m" || gotArgs[1] != "5" || gotArgs[2] != "--json" ||
		gotArgs[3] != "--timeout" || gotArgs[4] != "60" || gotArgs[5] != "--" ||
		gotArgs[6] != "JEV 接口地址是什么？" || gotArgs[7] != `D:\docs` {
		t.Fatalf("unexpected search args: %v", gotArgs)
	}
	if len(passages) != 1 {
		t.Fatalf("unexpected passages: %+v", passages)
	}
	passage := passages[0]
	if passage.AbsolutePath != `D:\docs\docs\JEV.md` || passage.StartLine != 12 || passage.EndLine != 18 ||
		passage.Content != "POST https://api.typesafe.ai/v1/systemone" || passage.Heading != "接入信息" {
		t.Fatalf("unexpected passage: %+v", passage)
	}
	if passage.Path != "docs/JEV.md" {
		t.Fatalf("unexpected display path: %q", passage.Path)
	}
}

func TestClientSearchSurfacesCLIError(t *testing.T) {
	client := &Client{
		bin: "sag",
		run: func(_ context.Context, _ string, _ []string) ([]byte, []byte, error) {
			return nil, []byte("JEV 未配置，请运行 sag config"), errors.New("exit status 1")
		},
	}
	_, err := client.Search(context.Background(), `D:\docs`, "问题", 3)
	if err == nil || !strings.Contains(err.Error(), "JEV 未配置") {
		t.Fatalf("expected CLI error, got %v", err)
	}
}

func TestClientRetrieveMergesAndDeduplicates(t *testing.T) {
	calls := 0
	client := &Client{
		bin: "sag",
		run: func(_ context.Context, _ string, args []string) ([]byte, []byte, error) {
			calls++
			dir := args[len(args)-1]
			var result []Passage
			if dir == `D:\a` {
				result = []Passage{
					{AbsolutePath: `\\?\D:\a\one.md`, StartLine: 1, EndLine: 2, Content: "a1"},
					{AbsolutePath: `\\?\D:\a\two.md`, StartLine: 3, EndLine: 4, Content: "a2"},
				}
			} else {
				result = []Passage{
					{AbsolutePath: `\\?\D:\b\one.md`, StartLine: 5, EndLine: 6, Content: "b1"},
					{AbsolutePath: `\\?\D:\b\two.md`, StartLine: 7, EndLine: 8, Content: "b2"},
				}
			}
			raw, _ := json.Marshal(searchResponse{Results: result})
			return raw, nil, nil
		},
	}
	passages, err := client.Retrieve(context.Background(), []string{`D:\a`, `D:\b`}, "问题", 3)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("expected one call per directory, got %d", calls)
	}
	if len(passages) != 3 {
		t.Fatalf("expected 3 merged passages, got %+v", passages)
	}
	if passages[0].Content != "a1" || passages[1].Content != "b1" || passages[2].Content != "a2" {
		t.Fatalf("unexpected round-robin order: %+v", passages)
	}
}

func TestFormatPassagesIncludesPathLinesAndHeading(t *testing.T) {
	passages := []Passage{{
		AbsolutePath: `\\?\D:\docs\JEV.md`,
		StartLine:    12,
		EndLine:      15,
		Heading:      "接入信息",
		Content:      "JEV 必须指向 TypeSafe 的 /v1 接口。",
	}}
	got := FormatPassages(passages)
	for _, want := range []string{`D:\docs\JEV.md`, "第 12-15 行", "接入信息", "JEV 必须指向 TypeSafe 的 /v1 接口。"} {
		if !strings.Contains(got, want) {
			t.Fatalf("formatted passage missing %q: %s", want, got)
		}
	}
	citations := Citations(passages)
	if len(citations) != 1 || citations[0].Path != `D:\docs\JEV.md` || citations[0].StartLine != 12 || citations[0].EndLine != 15 {
		t.Fatalf("unexpected citations: %+v", citations)
	}
}

func TestFormatPassagesCapsPromptSize(t *testing.T) {
	long := strings.Repeat("条", MaxPromptRunes+500)
	got := FormatPassages([]Passage{{AbsolutePath: `D:\docs\long.md`, StartLine: 1, EndLine: 2, Content: long}})
	if len([]rune(got)) > MaxPromptRunes+64 {
		t.Fatalf("formatted passage is too long: %d runes", len([]rune(got)))
	}
	if !strings.Contains(got, "知识库原文已截断") {
		t.Fatalf("expected truncation marker: %s", got[len(got)-120:])
	}
}
