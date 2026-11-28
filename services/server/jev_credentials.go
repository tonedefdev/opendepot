package main

import (
	"context"
	"errors"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	opendepotv1alpha1 "github.com/tonedefdev/opendepot/api/v1alpha1"
	"github.com/tonedefdev/opendepot/pkg/jev"
)

// defaultJevSecretKey is the Secret key that holds the Jev token when a reference omits its key.
const defaultJevSecretKey = "jevToken"

// ErrJevUnavailable means that no Jev token is available to the caller. Its message is the stable API code.
var ErrJevUnavailable = errors.New("jev_unavailable")

// jevAPI is the part of the Jev client that the server calls. *jev.Client satisfies it.
type jevAPI interface {
	Suggest(ctx context.Context, token, task string, candidates []jev.Candidate, shortlist int) (*jev.SuggestResult, error)
	AdviseLink(ctx context.Context, token string, from, to jev.AgentProfile) (*jev.LinkAdvice, error)
	AdviseRetry(ctx context.Context, token string, in jev.RetryInput) (*jev.RetryAdvice, error)
}

// jevAgentHandler serves the Jev-backed agent endpoints. DefaultSecretName names the Secret in the server namespace
// that holds the token for callers without a jevSecretRef. An empty name means that only bound callers have a token.
type jevAgentHandler struct {
	jev               jevAPI
	defaultSecretName string
}

// newJevAgentHandler returns the handler for the Jev-backed agent endpoints.
func newJevAgentHandler(client jevAPI, defaultSecretName string) *jevAgentHandler {
	return &jevAgentHandler{jev: client, defaultSecretName: defaultSecretName}
}

// resolveJevToken returns the Jev token for the caller. The token comes from the GroupBinding's jevSecretRef when it
// is set. Otherwise it comes from the default Secret, which callers without a binding use too. Both Secrets are read
// from the server namespace only. It returns ErrJevUnavailable when no token is available. The token is never logged.
func resolveJevToken(ctx context.Context, cs *kubernetes.Clientset, binding *opendepotv1alpha1.GroupBinding, defaultSecretName string) (string, error) {
	secretName := defaultSecretName
	key := defaultJevSecretKey
	bindingName := ""

	if binding != nil {
		bindingName = binding.Name
		if ref := binding.Spec.JevSecretRef; ref != nil && ref.Name != "" {
			secretName = ref.Name
			if ref.Key != "" {
				key = ref.Key
			}
		}
	}

	if secretName == "" || cs == nil {
		return "", ErrJevUnavailable
	}

	secret, err := cs.CoreV1().Secrets(*opendepotServerNamespace).Get(ctx, secretName, metav1.GetOptions{})
	if err != nil {
		logger.Info("jev: credential secret unavailable", "secret", secretName, "binding", bindingName)

		return "", ErrJevUnavailable
	}

	token := strings.TrimSpace(string(secret.Data[key]))
	if token == "" {
		logger.Info("jev: credential secret has no token", "secret", secretName, "binding", bindingName)

		return "", ErrJevUnavailable
	}

	return token, nil
}
