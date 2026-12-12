package webhook

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReservedWebhookDestinations(t *testing.T) {
	previous := AllowPrivateIPs
	AllowPrivateIPs = false
	t.Cleanup(func() { AllowPrivateIPs = previous })

	var reached atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	require.NoError(t, err)
	for _, host := range []string{"0.0.0.0", "::", "127.0.0.1", "::1"} {
		target := "http://" + net.JoinHostPort(host, port) + "/hook"
		require.Error(t, ValidateURL(target))
		require.Error(t, Post(&WebhookRequestPayload{URL: target}))
	}
	require.False(t, reached.Load())
	require.True(t, isReservedIP(net.ParseIP("100.64.0.1")))
	require.False(t, isReservedIP(net.ParseIP("93.184.216.34")))
}
