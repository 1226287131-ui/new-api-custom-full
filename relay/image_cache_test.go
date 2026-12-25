package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const imageCacheTestPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func TestImageCacheJobPreservesRequestOwnerAndPublicOrigin(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "https://retail.example/v1/chat/completions", nil)
	c.Request.Header.Set("X-Forwarded-Host", "public.example")
	c.Set(common.RequestIdKey, "image-request")
	info := &relaycommon.RelayInfo{UserId: 42, ChannelMeta: &relaycommon.ChannelMeta{}}
	body := []byte(`{"choices":[{"message":{"content":"![result](https://images.example/result.png)"}}]}`)
	job := prepareImageCacheJob(c, info, body)
	require.NotNil(t, job)
	assert.Equal(t, "image-request", job.RequestID)
	assert.Equal(t, 42, job.UserID)
	require.Len(t, job.Sources, 1)
	assert.Equal(t, "https://images.example/result.png", job.Sources[0].URL)
	c.Request.Header.Set("X-Forwarded-Host", "changed.example")
	assert.Equal(t, "public.example", job.Request.Header.Get("X-Forwarded-Host"))
	assert.Equal(t, "retail.example", job.Request.Host)
	c.Set(common.RequestIdKey, "")
	assert.Nil(t, prepareImageCacheJob(c, info, body))
}

func TestImageCacheResponseFormats(t *testing.T) {
	dataURL := "data:image/png;base64," + imageCacheTestPNG
	for _, tc := range []struct {
		name, body, wantURL, wantData string
	}{
		{name: "Gemini inline data", body: `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"` + imageCacheTestPNG + `"}}]}}]}`, wantData: dataURL},
		{name: "Gemini snake case", body: `{"candidates":[{"content":{"parts":[{"inline_data":{"mime_type":"image/png","data":"` + imageCacheTestPNG + `"}}]}}]}`, wantData: dataURL},
		{name: "Gemini SSE", body: "data: {\"candidates\":[{\"content\":{\"parts\":[{\"inlineData\":{\"mimeType\":\"image/png\",\"data\":\"" + imageCacheTestPNG + "\"}}]}}]}\n\n", wantData: dataURL},
		{name: "chat structured image", body: `{"choices":[{"message":{"content":[{"type":"image_url","image_url":{"url":"https://images.example/result.png"}}]}}]}`, wantURL: "https://images.example/result.png"},
		{name: "chat Markdown", body: `{"choices":[{"message":{"content":"![result](<https://images.example/result.png>)"}}]}`, wantURL: "https://images.example/result.png"},
		{name: "chat split Markdown SSE", body: "data: {\"choices\":[{\"delta\":{\"content\":\"![result](https://images.\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"example/result.png)\"}}]}\n\ndata: [DONE]\n\n", wantURL: "https://images.example/result.png"},
		{name: "Markdown inline image", body: `{"choices":[{"message":{"content":"![result](` + dataURL + `)"}}]}`, wantData: dataURL},
		{name: "text URL is not an image", body: `{"choices":[{"message":{"content":"See https://example.com"}}]}`},
		{name: "audio inline data is excluded", body: `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"audio/wav","data":"AAAA"}}]}}]}`},
		{name: "tool arguments are excluded", body: `{"choices":[{"message":{"tool_calls":[{"function":{"arguments":{"url":"https://images.example/input.png"}}}]}}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sources := service.ExtractImageSources([]byte(tc.body), "application/json")
			if tc.wantURL == "" && tc.wantData == "" {
				assert.Empty(t, sources)
				return
			}
			require.Len(t, sources, 1)
			assert.Equal(t, tc.wantURL, sources[0].URL)
			assert.Equal(t, tc.wantData, sources[0].DataURL)
		})
	}
}

func TestImageCacheCapturePreservesStreamingAndBoundsMemory(t *testing.T) {
	previousLimit := constant.MaxFileDownloadMB
	constant.MaxFileDownloadMB = 1
	t.Cleanup(func() { constant.MaxFileDownloadMB = previousLimit })
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	writer := &imageResponseCaptureWriter{ResponseWriter: c.Writer}
	_, err := writer.WriteString("data: first\n\n")
	require.NoError(t, err)
	writer.Flush()
	assert.True(t, recorder.Flushed)
	assert.Equal(t, "data: first\n\n", recorder.Body.String())
	assert.Equal(t, recorder.Body.Bytes(), writer.Bytes())
	large := strings.Repeat("x", 1<<20)
	_, err = writer.Write([]byte(large))
	require.NoError(t, err)
	_, err = writer.WriteString("data: [DONE]\n\n")
	require.NoError(t, err)
	assert.Empty(t, writer.Bytes())
	assert.Equal(t, "data: first\n\n"+large+"data: [DONE]\n\n", recorder.Body.String())
}

func TestImageCacheResponseExpectedOnlyForImageResponses(t *testing.T) {
	previousLogs := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = previousLogs })
	for _, tc := range []struct {
		name string
		info *relaycommon.RelayInfo
		want bool
	}{
		{name: "banana model", info: &relaycommon.RelayInfo{OriginModelName: "Nano Banana 3"}, want: true},
		{name: "seedream model", info: &relaycommon.RelayInfo{OriginModelName: "Seedream 5.5"}, want: true},
		{name: "mapped upstream image model", info: &relaycommon.RelayInfo{OriginModelName: "public-chat-model", ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-image-2"}}, want: true},
		{name: "OpenAI image modality", info: &relaycommon.RelayInfo{OriginModelName: "provider-model", Request: &dto.GeneralOpenAIRequest{Modalities: json.RawMessage(`["text","image"]`)}}, want: true},
		{name: "Gemini image config", info: &relaycommon.RelayInfo{OriginModelName: "provider-model", Request: &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{ImageConfig: json.RawMessage(`{"aspectRatio":"1:1"}`)}}}, want: true},
		{name: "resolution-priced model", info: &relaycommon.RelayInfo{PriceData: hosttypes.PriceData{ImageResolutionTier: "2K"}}, want: true},
		{name: "ordinary chat", info: &relaycommon.RelayInfo{OriginModelName: "gpt-4o"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, imageCacheResponseExpected(tc.info))
		})
	}
	common.LogConsumeEnabled = false
	assert.False(t, imageCacheResponseExpected(&relaycommon.RelayInfo{OriginModelName: "Nano Banana 3"}))
}
