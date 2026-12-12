package v1

import (
	"context"
	"net"
	"net/http"
	"sync"

	"connectrpc.com/connect"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"golang.org/x/sync/semaphore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/ratelimit"
	"github.com/usememos/memos/plugin/markdown"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

type APIV1Service struct {
	v1pb.UnimplementedInstanceServiceServer
	v1pb.UnimplementedDiaryServiceServer
	v1pb.UnimplementedAuthServiceServer
	v1pb.UnimplementedUserServiceServer
	v1pb.UnimplementedMemoServiceServer
	v1pb.UnimplementedAttachmentServiceServer
	v1pb.UnimplementedShortcutServiceServer
	v1pb.UnimplementedActivityServiceServer
	v1pb.UnimplementedIdentityProviderServiceServer

	limits            ratelimit.Limiter
	sessionMu         sync.Mutex // serialize refresh rotation and password resets
	accountMu         sync.Mutex // protect first/last administrator transitions
	migrationMu       sync.Mutex
	attachmentUploads uploadSessions[attachmentUploadState]
	importUploads     uploadSessions[importState]
	Secret            string
	Profile           *profile.Profile
	Store             *store.Store
	MarkdownService   markdown.Service
	SSEHub            *SSEHub

	// thumbnailSemaphore limits concurrent thumbnail generation to prevent memory exhaustion
	thumbnailSemaphore *semaphore.Weighted
}

func NewAPIV1Service(secret string, profile *profile.Profile, store *store.Store) *APIV1Service {
	markdownService := markdown.NewService(
		markdown.WithTagExtension(),
	)
	return &APIV1Service{
		limits:             ratelimit.NewMemoryLimiter(ratelimit.DefaultPolicy()),
		Secret:             secret,
		Profile:            profile,
		Store:              store,
		MarkdownService:    markdownService,
		SSEHub:             NewSSEHub(),
		thumbnailSemaphore: semaphore.NewWeighted(3), // Limit to 3 concurrent thumbnail generations
	}
}

// RegisterGateway registers the gRPC-Gateway and Connect handlers with the given Echo instance.
func (s *APIV1Service) RegisterGateway(ctx context.Context, echoServer *echo.Echo) error {
	// Auth middleware for gRPC-Gateway - runs after routing, has access to method name.
	// Uses the same PublicMethods config as the Connect AuthInterceptor.
	authenticator := auth.NewAuthenticator(s.Store, s.Secret)
	gatewayAuthMiddleware := func(next runtime.HandlerFunc) runtime.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
			ctx := r.Context()

			// Get the RPC method name from context (set by grpc-gateway after routing)
			rpcMethod, ok := runtime.RPCMethod(ctx)

			// Extract credentials from HTTP headers
			authHeader := r.Header.Get("Authorization")

			result := authenticator.Authenticate(ctx, authHeader)

			// Enforce authentication for non-public methods
			// If rpcMethod cannot be determined, allow through, service layer will handle visibility checks
			if result == nil && ok && !IsPublicMethod(rpcMethod) {
				http.Error(w, `{"code": 16, "message": "authentication required"}`, http.StatusUnauthorized)
				return
			}

			// Apply auth result to context (no-op when result is nil for public endpoints)
			if result != nil {
				ctx = auth.ApplyToContext(ctx, result)
				r = r.WithContext(ctx)
			}

			next(w, r, pathParams)
		}
	}

	// Create gRPC-Gateway mux with auth middleware.
	gwMux := runtime.NewServeMux(
		runtime.WithMiddlewares(gatewayAuthMiddleware),
	)
	if err := v1pb.RegisterDiaryServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterInstanceServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterAuthServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterUserServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterMemoServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterAttachmentServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterShortcutServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterActivityServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	if err := v1pb.RegisterIdentityProviderServiceHandlerServer(ctx, gwMux, s); err != nil {
		return err
	}
	gwGroup := echoServer.Group("")
	gwGroup.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
	}))
	// Register SSE endpoint with same CORS as rest of /api/v1.
	gwGroup.GET("/api/v1/sse", func(c *echo.Context) error {
		return handleSSE(c, s.SSEHub, auth.NewAuthenticator(s.Store, s.Secret))
	})
	gwGroup.POST("/api/v1/admin/sqlite/compact", func(c *echo.Context) error {
		ctx := c.Request().Context()
		authHeader := c.Request().Header.Get("Authorization")
		authResult := authenticator.Authenticate(ctx, authHeader)
		if authResult == nil {
			return c.String(http.StatusUnauthorized, "authentication required")
		}

		ctx = auth.ApplyToContext(ctx, authResult)
		user, err := s.fetchCurrentUser(ctx)
		if err != nil {
			return c.String(http.StatusInternalServerError, "failed to get current user")
		}
		if user == nil {
			return c.String(http.StatusUnauthorized, "user not authenticated")
		}
		if !isSuperUser(user) {
			return c.String(http.StatusForbidden, "permission denied")
		}
		if s.Profile.Driver != "sqlite" {
			return c.String(http.StatusBadRequest, "compact is only supported for sqlite")
		}

		db := s.Store.GetDriver().GetDB()
		if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE);"); err != nil {
			st := status.Convert(status.Errorf(codes.Internal, "failed to checkpoint sqlite wal: %v", err))
			return c.String(http.StatusInternalServerError, st.Message())
		}
		if _, err := db.ExecContext(ctx, "VACUUM;"); err != nil {
			st := status.Convert(status.Errorf(codes.Internal, "failed to vacuum sqlite: %v", err))
			return c.String(http.StatusInternalServerError, st.Message())
		}

		return c.JSON(http.StatusOK, map[string]bool{"ok": true})
	})
	handler := echo.WrapHandler(prepareAPIRequest(gwMux))

	gwGroup.Any("/api/v1/*", handler)
	gwGroup.Any("/file/*", handler)

	// Connect handlers for browser clients (replaces grpc-web).
	logStacktraces := s.Profile.Demo
	connectInterceptors := connect.WithInterceptors(
		NewMetadataInterceptor(), // Convert HTTP headers to gRPC metadata first
		NewLoggingInterceptor(logStacktraces),
		NewRecoveryInterceptor(logStacktraces),
		NewAuthInterceptor(s.Store, s.Secret),
	)
	connectMux := http.NewServeMux()
	connectHandler := NewConnectServiceHandler(s)
	connectHandler.RegisterConnectHandlers(connectMux, connectInterceptors)

	// Wrap with CORS for browser access
	corsHandler := middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowHeaders: []string{"*"},
	})
	connectGroup := echoServer.Group("", corsHandler)
	connectGroup.Any("/memos.api.v1.*", echo.WrapHandler(prepareAPIRequest(connectMux)))

	return nil
}

type apiPeer struct{}

func requestPeer(ctx context.Context) string {
	if peer, ok := ctx.Value(apiPeer{}).(string); ok {
		return peer
	}
	return ""
}

// Bound upload bodies before decoding, and use the transport peer for IP quotas.
// Client-provided forwarding headers are not an authentication boundary.
func prepareAPIRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/attachments:upload", "/memos.api.v1.AttachmentService/UploadAttachment", "/api/v1/diary:import", "/memos.api.v1.DiaryService/ImportMemoArchive":
			r.Body = http.MaxBytesReader(w, r.Body, uploadRequestLimit)
		default:
			// All other RPCs keep their configured transport limit.
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), apiPeer{}, host)))
	})
}

func (s *APIV1Service) charge(scope ratelimit.Scope, key string) error {
	if s.limits != nil && !s.limits.Consume(scope, key, 1).Allowed {
		return status.Errorf(codes.ResourceExhausted, "too many requests, try again later")
	}
	return nil
}
