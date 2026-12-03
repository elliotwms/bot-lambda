package bot_lambda

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/bwmarrin/discordgo"
	"github.com/neilotoole/slogt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type PingStage struct {
	t           *testing.T
	require     *require.Assertions
	handler     func(context.Context, *events.LambdaFunctionURLRequest) (*events.LambdaFunctionURLResponse, error)
	res         *events.LambdaFunctionURLResponse
	assert      *assert.Assertions
	privateKey  ed25519.PrivateKey
	omitHeaders bool
	httpMethod  string
	logs        *logRecorder
}

func NewPingStage(t *testing.T) (*PingStage, *PingStage, *PingStage) {
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err)
	}

	logs := &logRecorder{}

	s := &PingStage{
		t:          t,
		assert:     assert.New(t),
		require:    require.New(t),
		handler:    New(publicKey, WithLogger(slog.New(&recordingHandler{Handler: slogt.New(t).Handler(), logs: logs}))).HandleRequest,
		privateKey: privateKey,
		httpMethod: http.MethodPost,
		logs:       logs,
	}

	return s, s, s
}

func (s *PingStage) and() *PingStage {
	return s
}

func (s *PingStage) a_ping_is_sent() *PingStage {
	bs, err := json.Marshal(&discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			Type: discordgo.InteractionPing,
		},
	})
	s.require.NoError(err)

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sign := ed25519.Sign(s.privateKey, append([]byte(ts), bs...))

	req := &events.LambdaFunctionURLRequest{
		RequestContext: events.LambdaFunctionURLRequestContext{
			HTTP: events.LambdaFunctionURLRequestContextHTTPDescription{Method: s.httpMethod},
		},
		Body: string(bs),
	}

	if !s.omitHeaders {
		req.Headers = map[string]string{
			"X-Signature-Ed25519":   hex.EncodeToString(sign),
			"X-Signature-Timestamp": ts,
		}
	}

	ctx := context.Background()

	s.res, err = s.handler(ctx, req)
	s.require.NoError(err)

	return s
}

func (s *PingStage) the_status_code_should_be(code int) *PingStage {
	s.assert.Equal(code, s.res.StatusCode)

	return s
}

func (s *PingStage) a_pong_should_be_received() {
	var res *discordgo.InteractionResponse

	err := json.Unmarshal([]byte(s.res.Body), &res)
	s.require.NoError(err)

	s.assert.Equal(discordgo.InteractionResponsePong, res.Type)
}

func (s *PingStage) an_invalid_signature() {
	// trigger an invalid signature by changing the private key
	_, k, err := ed25519.GenerateKey(nil)
	s.require.NoError(err)

	s.privateKey = k
}

func (s *PingStage) request_will_omit_signature_headers() {
	s.omitHeaders = true
}

func (s *PingStage) request_will_have_method(method string) {
	s.httpMethod = method
}

func (s *PingStage) nothing_should_be_logged_at_error_level() *PingStage {
	for _, r := range s.logs.all() {
		s.assert.Less(r.Level, slog.LevelError, "unexpected error log: %s", r.Message)
	}

	return s
}

// logRecorder keeps every record logged through a recordingHandler, so stages can assert on log levels.
type logRecorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (l *logRecorder) all() []slog.Record {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]slog.Record(nil), l.records...)
}

// recordingHandler passes records on to Handler and also keeps them in logs.
type recordingHandler struct {
	slog.Handler
	logs *logRecorder
}

func (h *recordingHandler) Handle(ctx context.Context, r slog.Record) error {
	h.logs.mu.Lock()
	h.logs.records = append(h.logs.records, r.Clone())
	h.logs.mu.Unlock()

	return h.Handler.Handle(ctx, r)
}

func (h *recordingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &recordingHandler{Handler: h.Handler.WithAttrs(attrs), logs: h.logs}
}

func (h *recordingHandler) WithGroup(name string) slog.Handler {
	return &recordingHandler{Handler: h.Handler.WithGroup(name), logs: h.logs}
}
