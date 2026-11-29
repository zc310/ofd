package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/creator"
)

func TestHTMLWebPRequestAndValidation(t *testing.T) {
	s, _, _ := newTestServer(t)
	s.convert.DefaultOptions = []converter.Option{converter.DPI(24)}
	client := newPipeServer(t, s.Handler())
	input, err := creator.Marshal(creator.Document{
		ID: "http-webp", PageSize: creator.PageSize{Width: 20, Height: 20},
		Pages: []creator.Page{{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	payload := base64.StdEncoding.EncodeToString(input)
	body := `{"input":{"kind":"upload","file_name":"a.ofd","bytes":"` + payload +
		`"},"output":{"kind":"stream","format":"html","html_format":"webp"}}`
	var request map[string]any
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatal(err)
	}
	loadAPIContract(t).validate(t, "/components/schemas/ConvertRequest", request)
	got := do(t, client, http.MethodPost, "/v1/convert", body)
	if got.status != http.StatusOK || !strings.Contains(got.body, "data:image/webp;base64,") {
		t.Fatalf("HTML WebP 响应 = %d: %s", got.status, truncate(got.body))
	}
	for _, output := range []string{
		`{"kind":"stream","format":"html","html_format":"invalid"}`,
		`{"kind":"dir","format":"pdf","html_format":"webp"}`,
	} {
		body = `{"input":{"kind":"upload","file_name":"a.ofd","bytes":"` + payload +
			`"},"output":` + output + `}`
		got = do(t, client, http.MethodPost, "/v1/convert", body)
		if got.status != http.StatusBadRequest {
			t.Fatalf("非法 HTML 格式应返回 400: %d %s", got.status, got.body)
		}
	}
}

func TestHTMLWebPRawQuery(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/convert?to=html&html_format=webp", nil)
	if err != nil {
		t.Fatal(err)
	}
	request, err := requestFromQuery(req, []byte("ofd"), "input.ofd")
	if err != nil {
		t.Fatal(err)
	}
	if request.Output.HTMLFormat != "webp" {
		t.Fatalf("裸上传 HTML 格式 = %q", request.Output.HTMLFormat)
	}
}
