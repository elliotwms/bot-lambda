package sessionprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/require"
	"github.com/winebarrel/secretlamb"
)

type SessionStage struct {
	t        *testing.T
	require  *require.Assertions
	session  *discordgo.Session
	err      error
	requests atomic.Int32
}

func NewSessionStage(t *testing.T) (*SessionStage, *SessionStage, *SessionStage) {
	s := &SessionStage{
		t:       t,
		require: require.New(t),
	}

	return s, s, s
}

func (s *SessionStage) and() *SessionStage {
	return s
}

func (s *SessionStage) a_parameter_named_x_with_value_y(x, y string) *SessionStage {
	return s.param_store_will_return(func(w http.ResponseWriter, r *http.Request) {
		bs, _ := json.Marshal(secretlamb.ParameterOutput{
			Parameter: secretlamb.ParameterOutputParameter{
				Name:  x,
				Value: y,
			},
		})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(bs)
	})
}

func (s *SessionStage) param_store_will_return(f http.HandlerFunc) *SessionStage {
	// keep retry delays short so the tests stay fast
	attempts, delay := notReadyAttempts, notReadyDelay
	notReadyDelay = time.Millisecond
	s.t.Cleanup(func() { notReadyAttempts, notReadyDelay = attempts, delay })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		f(w, r)
	}))
	s.t.Cleanup(server.Close)

	u, err := url.Parse(server.URL)
	s.require.NoError(err)

	s.t.Setenv("PARAMETERS_SECRETS_EXTENSION_HTTP_PORT", u.Port())

	return s
}

func (s *SessionStage) a_new_session_from_param_store_is_requested_with_param_named(name string) *SessionStage {
	ctx := context.Background()

	s.session, s.err = ParamStore(name)(ctx)

	return s
}

func (s *SessionStage) no_error_should_be_returned() *SessionStage {
	s.require.NoError(s.err)

	return s

}

func (s *SessionStage) the_session_has_token(token string) {
	s.require.NotNil(s.session)
	s.require.Equal(token, s.session.Token)
}

func (s *SessionStage) an_error_should_be_returned(err string) {
	s.require.ErrorContains(s.err, err)
}

func (s *SessionStage) the_param_store_server_is_unavailable() *SessionStage {
	return s.param_store_will_return(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
}

// the_param_store_is_not_ready_for_n_requests mimics the extension starting up: it answers the first n requests as
// the extension does before it is ready, then serves the parameter.
func (s *SessionStage) the_param_store_is_not_ready_for_n_requests_then_has_parameter_x_with_value_y(n int32, x, y string) *SessionStage {
	bs, _ := json.Marshal(secretlamb.ParameterOutput{
		Parameter: secretlamb.ParameterOutputParameter{Name: x, Value: y},
	})

	return s.param_store_will_return(func(w http.ResponseWriter, r *http.Request) {
		if s.requests.Load() <= n {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("not ready to serve traffic, please wait"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(bs)
	})
}

func (s *SessionStage) the_param_store_returns_bad_request(body string) *SessionStage {
	return s.param_store_will_return(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(body))
	})
}

func (s *SessionStage) the_param_store_received_n_requests(n int32) *SessionStage {
	s.require.Equal(n, s.requests.Load())

	return s
}
