package sessionprovider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/elliotwms/bot-lambda/internal/tracing"
	"github.com/winebarrel/secretlamb"
)

type Provider func(ctx context.Context) (*discordgo.Session, error)

// ParamStore initialises the Discord Session using the token stored in param store
func ParamStore(paramName string) Provider {
	return func(ctx context.Context) (s *discordgo.Session, err error) {
		ctx, span := tracing.Start(ctx, "param store")
		defer func() { tracing.End(span, err) }()
		if paramName == "" {
			return nil, errors.New("empty discord token paramstore parameter name")
		}

		parameters := secretlamb.MustNewParameters()
		parameters.HTTPClient = tracing.Client(parameters.HTTPClient)

		p, err := getParameter(ctx, parameters, paramName)
		if err != nil {
			return nil, err
		}

		if p == nil || p.Parameter.Value == "" {
			return nil, fmt.Errorf("parameter empty")
		}

		s, _ = discordgo.New("Bot " + p.Parameter.Value)
		s.Client = tracing.Client(s.Client)

		return s, nil
	}
}

// notReadyAttempts and notReadyDelay bound how long getParameter waits for the extension: delays of 50, 100, 200 and
// 400ms, 750ms in all.
var (
	notReadyAttempts = 5
	notReadyDelay    = 50 * time.Millisecond
)

// getParameter fetches the parameter, retrying while the extension is still starting. On a cold start Lambda can send
// the first invocation before the Parameters and Secrets extension serves requests, and the extension answers those
// with a 400 whose body is "not ready to serve traffic, please wait". secretlamb returns that as a plain error, so it
// can only be recognised by its text. Every other error, including other 400s, is returned at once.
func getParameter(ctx context.Context, parameters *secretlamb.Parameters, name string) (*secretlamb.ParameterOutput, error) {
	delay := notReadyDelay
	for attempt := 1; ; attempt++ {
		p, err := parameters.GetWithContext(ctx, name, secretlamb.ParameterWithDecryption())
		if err == nil || attempt == notReadyAttempts || !strings.Contains(err.Error(), "not ready to serve traffic") {
			return p, err
		}

		select {
		case <-ctx.Done():
			return nil, errors.Join(err, ctx.Err())
		case <-time.After(delay):
		}
		delay *= 2
	}
}

// Cached wraps a Provider, ensuring it is only called until it succeeds. Errors are not cached, so a transient failure
// (e.g. fetching the token) is retried on the next call rather than failing every call for the lifetime of the process.
func Cached(f Provider) Provider {
	var v *discordgo.Session
	var mu sync.Mutex

	return func(ctx context.Context) (*discordgo.Session, error) {
		mu.Lock()
		defer mu.Unlock()

		if v != nil {
			return v, nil
		}

		s, err := f(ctx)
		if err != nil {
			return nil, err
		}

		v = s

		return v, nil
	}
}

// Static will always return the provided session.
func Static(s *discordgo.Session) Provider {
	return func(ctx context.Context) (*discordgo.Session, error) {
		return s, nil
	}
}
