package grpc

import (
	"context"
	"strings"

	"github.com/vamotec/nebula/pkg/auth"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// Context keys for gRPC
type grpcContextKey string

const (
	UserClaimsCtxKey grpcContextKey = "user_claims"
	UserInfoCtxKey   grpcContextKey = "user_info"
)

// JWTUnaryInterceptor JWT 认证拦截器（一元 RPC）
func JWTUnaryInterceptor(verifier *auth.JWTVerifier, logger *zap.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		// 从 metadata 提取 token
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			logger.Warn("missing metadata in gRPC request",
				zap.String("method", info.FullMethod),
			)
			return nil, status.Error(codes.Unauthenticated, "missing metadata")
		}

		// 获取 authorization header
		authHeaders := md.Get("authorization")
		if len(authHeaders) == 0 {
			logger.Warn("missing authorization header",
				zap.String("method", info.FullMethod),
			)
			return nil, status.Error(codes.Unauthenticated, "missing authorization token")
		}

		// 提取 token（移除 "Bearer " 前缀）
		tokenString := strings.TrimPrefix(authHeaders[0], "Bearer ")

		// 验证 token
		claims, err := verifier.VerifyToken(tokenString)
		if err != nil {
			logger.Warn("invalid JWT token",
				zap.String("method", info.FullMethod),
				zap.Error(err),
			)
			return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
		}

		// 将用户信息注入 context
		ctx = context.WithValue(ctx, UserClaimsCtxKey, claims)
		ctx = context.WithValue(ctx, UserInfoCtxKey, claims.ToUserInfo())

		logger.Debug("authenticated gRPC request",
			zap.String("method", info.FullMethod),
			zap.String("user_id", claims.UserID),
			zap.Strings("roles", claims.Roles),
		)

		// 调用实际的处理器
		return handler(ctx, req)
	}
}

// JWTStreamInterceptor JWT 认证拦截器（流式 RPC）
func JWTStreamInterceptor(verifier *auth.JWTVerifier, logger *zap.Logger) grpc.StreamServerInterceptor {
	return func(
		srv interface{},
		ss grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		// 从 metadata 提取 token
		md, ok := metadata.FromIncomingContext(ss.Context())
		if !ok {
			logger.Warn("missing metadata in gRPC stream",
				zap.String("method", info.FullMethod),
			)
			return status.Error(codes.Unauthenticated, "missing metadata")
		}

		// 获取 authorization header
		authHeaders := md.Get("authorization")
		if len(authHeaders) == 0 {
			logger.Warn("missing authorization header in stream",
				zap.String("method", info.FullMethod),
			)
			return status.Error(codes.Unauthenticated, "missing authorization token")
		}

		// 提取 token
		tokenString := strings.TrimPrefix(authHeaders[0], "Bearer ")

		// 验证 token
		claims, err := verifier.VerifyToken(tokenString)
		if err != nil {
			logger.Warn("invalid JWT token in stream",
				zap.String("method", info.FullMethod),
				zap.Error(err),
			)
			return status.Error(codes.Unauthenticated, "invalid or expired token")
		}

		// 创建新的 context 并注入用户信息
		ctx := context.WithValue(ss.Context(), UserClaimsCtxKey, claims)
		ctx = context.WithValue(ctx, UserInfoCtxKey, claims.ToUserInfo())

		logger.Debug("authenticated gRPC stream",
			zap.String("method", info.FullMethod),
			zap.String("user_id", claims.UserID),
		)

		// 包装 ServerStream 以使用新的 context
		wrappedStream := &authenticatedStream{
			ServerStream: ss,
			ctx:          ctx,
		}

		// 调用实际的处理器
		return handler(srv, wrappedStream)
	}
}

// authenticatedStream 包装 ServerStream 以注入新的 context
type authenticatedStream struct {
	grpc.ServerStream
	ctx context.Context
}

// Context 返回带有用户信息的 context
func (s *authenticatedStream) Context() context.Context {
	return s.ctx
}

// OptionalJWTUnaryInterceptor 可选的 JWT 认证拦截器（一元 RPC，token 存在则验证）
func OptionalJWTUnaryInterceptor(verifier *auth.JWTVerifier, logger *zap.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		// 尝试从 metadata 提取 token
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok || len(md.Get("authorization")) == 0 {
			// 没有 token，直接继续
			return handler(ctx, req)
		}

		// 提取 token
		authHeaders := md.Get("authorization")
		tokenString := strings.TrimPrefix(authHeaders[0], "Bearer ")

		// 验证 token
		claims, err := verifier.VerifyToken(tokenString)
		if err != nil {
			// token 无效，但可选认证模式下继续执行
			logger.Debug("optional auth: invalid token",
				zap.String("method", info.FullMethod),
				zap.Error(err),
			)
			return handler(ctx, req)
		}

		// 将用户信息注入 context
		ctx = context.WithValue(ctx, UserClaimsCtxKey, claims)
		ctx = context.WithValue(ctx, UserInfoCtxKey, claims.ToUserInfo())

		return handler(ctx, req)
	}
}

// GetUserClaimsFromContext 从 gRPC context 获取用户 claims
func GetUserClaimsFromContext(ctx context.Context) (*auth.UserClaims, bool) {
	claims, ok := ctx.Value(UserClaimsCtxKey).(*auth.UserClaims)
	return claims, ok
}

// GetUserInfoFromContext 从 gRPC context 获取用户信息
func GetUserInfoFromContext(ctx context.Context) (*auth.UserInfo, bool) {
	userInfo, ok := ctx.Value(UserInfoCtxKey).(*auth.UserInfo)
	return userInfo, ok
}
