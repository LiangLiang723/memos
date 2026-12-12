package v1

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
)

type mapTransport func(*http.Request) (*http.Response, error)

func (f mapTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLocationLookupUsesServerCredentials(t *testing.T) {
	fake := &http.Client{Transport: mapTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "restapi.amap.com", r.URL.Host)
		require.Equal(t, "/v3/place/around", r.URL.Path)
		require.Equal(t, "sample-key", r.URL.Query().Get("key"))
		require.Len(t, r.URL.Query().Get("sig"), 32)
		require.NotContains(t, r.URL.String(), "secret")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"1","debug":"sample-key","pois":[{"name":"中央花园","distance":"25","type":"街区"}]}`))}, nil
	})}
	res, err := lookupAMap(t.Context(), fake, &v1pb.LookupLocationRequest{Latitude: 31, Longitude: 121, Radius: 200, Nearby: true}, &storepb.InstanceMapSetting{AmapApiKey: "sample-key", AmapSecurityKey: "secret"})
	require.NoError(t, err)
	require.Len(t, res.Places, 1)
	require.Equal(t, "中央花园", res.Places[0].Name)
	require.NotContains(t, protojson.Format(res), "sample-key")
}
