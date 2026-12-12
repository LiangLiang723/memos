package v1

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/internal/profile"
)

func TestConfiguredCallbackOrigin(t *testing.T) {
	s := &APIV1Service{Profile: &profile.Profile{InstanceURL: "https://notes.example:8443"}}
	require.NoError(t, s.validateSSORedirectURI("https://notes.example:8443/auth/callback"))
	for _, uri := range []string{
		"https://notes.example/auth/callback",
		"http://notes.example:8443/auth/callback",
		"https://other.example:8443/auth/callback",
		"https://notes.example:8443/auth/callback?next=other",
		"https://notes.example:8443/different",
	} {
		require.Equal(t, codes.InvalidArgument, status.Code(s.validateSSORedirectURI(uri)))
	}
}

func TestUploadSessionLimitExpiryAndShutdown(t *testing.T) {
	dir := t.TempDir()
	var sessions uploadSessions[struct{}]
	t.Cleanup(sessions.close)
	open := func(user int32) (string, *uploadSession[struct{}], error) {
		return sessions.create(dir, "chunk-", user, 100, struct{}{})
	}
	firstID, first, err := open(1)
	require.NoError(t, err)
	for i := 1; i < uploadMaxActivePerUser; i++ {
		_, _, err = open(1)
		require.NoError(t, err)
	}
	_, _, err = open(1)
	require.Equal(t, codes.ResourceExhausted, status.Code(err))
	_, other, err := open(2)
	require.NoError(t, err)
	first.mu.Lock()
	first.expireTime = time.Now().Add(-time.Second)
	first.mu.Unlock()
	_, err = sessions.resume(firstID, 1)
	require.Equal(t, codes.NotFound, status.Code(err))
	_, _, err = open(1)
	require.NoError(t, err)
	require.NoFileExists(t, first.path)
	require.FileExists(t, other.path)

	orphan := filepath.Join(dir, "chunk-orphan")
	recent := filepath.Join(dir, "chunk-recent")
	unrelated := filepath.Join(dir, "retained")
	for _, path := range []string{orphan, recent, unrelated} {
		require.NoError(t, os.WriteFile(path, []byte("test"), 0600))
	}
	past := time.Now().Add(-2 * uploadTTL)
	require.NoError(t, os.Chtimes(orphan, past, past))
	require.NoError(t, os.Chtimes(unrelated, past, past))
	sessions.mu.Lock()
	sessions.removeOrphansLocked(dir, time.Now())
	sessions.mu.Unlock()
	require.NoFileExists(t, orphan)
	require.FileExists(t, recent)
	require.FileExists(t, unrelated)
	sessions.close()
	require.NoFileExists(t, other.path)
	_, _, err = open(1)
	require.Equal(t, codes.Unavailable, status.Code(err))
}
