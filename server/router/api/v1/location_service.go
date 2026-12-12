package v1

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/internal/ratelimit"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
)

var amapClient = &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// LookupLocation forwards only bounded GCJ-02 location queries to the configured provider.
func (s *APIV1Service) LookupLocation(ctx context.Context, request *v1pb.LookupLocationRequest) (*v1pb.LookupLocationResponse, error) {
	user, err := s.fetchCurrentUser(ctx)
	if err != nil || user == nil {
		return nil, status.Errorf(codes.Unauthenticated, "user not authenticated")
	}
	if err := s.charge(ratelimit.ScopeMapUser, strconv.Itoa(int(user.ID))); err != nil {
		return nil, err
	}
	lat, lng := request.GetLatitude(), request.GetLongitude()
	if math.IsNaN(lat) || math.IsNaN(lng) || math.Abs(lat) > 90 || math.Abs(lng) > 180 || (request.GetRadius() != 200 && request.GetRadius() != 1000) {
		return nil, status.Errorf(codes.InvalidArgument, "invalid location or radius")
	}
	settings, err := s.Store.GetInstanceMemoRelatedSetting(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to load map settings")
	}
	cfg := settings.GetMapSetting()
	if cfg.GetProvider() != storepb.MapProvider_AMAP || cfg.GetAmapApiKey() == "" {
		return nil, status.Errorf(codes.FailedPrecondition, "AMap is not configured")
	}
	return lookupAMap(ctx, amapClient, request, cfg)
}

func lookupAMap(ctx context.Context, client *http.Client, request *v1pb.LookupLocationRequest, cfg *storepb.InstanceMapSetting) (*v1pb.LookupLocationResponse, error) {
	path := "/v3/geocode/regeo"
	location := strconv.FormatFloat(request.Longitude, 'f', 6, 64) + "," + strconv.FormatFloat(request.Latitude, 'f', 6, 64)
	query := url.Values{"extensions": {"all"}, "key": {cfg.AmapApiKey}, "location": {location}, "output": {"json"}, "radius": {strconv.Itoa(int(request.Radius))}}
	if request.Nearby {
		path = "/v3/place/around"
		query.Set("extensions", "base")
		query.Set("offset", "5")
		query.Set("page", "1")
		query.Set("sortrule", "distance")
	}
	if cfg.AmapSecurityKey != "" {
		// The provider specifies MD5 over the sorted, unescaped parameter string.
		raw, _ := url.QueryUnescape(query.Encode())
		query.Set("sig", fmt.Sprintf("%x", md5.Sum([]byte(raw+cfg.AmapSecurityKey))))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://restapi.amap.com"+path+"?"+query.Encode(), nil)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "invalid map request")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "map service unavailable")
	}
	defer res.Body.Close()
	// Empty AMap fields can be [] rather than strings. Never return provider
	// diagnostics, signed URLs or unrecognised response fields to the caller.
	type place struct{ Name, Type, Distance any }
	var data struct {
		Status    string
		POIs      []place
		Regeocode struct {
			Address          any `json:"formatted_address"`
			POIs             []place
			AddressComponent struct {
				City, District, Township any
				Neighborhood             struct{ Name any }
			}
		}
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&data) != nil || data.Status != "1" {
		return nil, status.Errorf(codes.Unavailable, "map lookup failed")
	}
	text := func(v any) string {
		if a, ok := v.([]any); ok && len(a) > 0 {
			v = a[0]
		}
		if value, ok := v.(string); ok {
			return value
		}
		return ""
	}
	area := data.Regeocode.AddressComponent
	result := &v1pb.LookupLocationResponse{City: text(area.City), District: text(area.District), Township: text(area.Township), Neighborhood: text(area.Neighborhood.Name), FormattedAddress: text(data.Regeocode.Address)}
	pois := data.Regeocode.POIs
	if request.Nearby {
		pois = data.POIs
	}
	for _, poi := range pois {
		if name := text(poi.Name); name != "" {
			result.Places = append(result.Places, &v1pb.LookupLocationResponse_Place{Name: name, Type: text(poi.Type), Distance: text(poi.Distance)})
		}
	}
	return result, nil
}
