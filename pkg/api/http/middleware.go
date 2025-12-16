package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/vamotec/nebula/pkg/auth"
	"go.uber.org/zap"
)

// Context keys for storing user information
type contextKey string

const (
	UserClaimsKey contextKey = "user_claims"
	UserInfoKey   contextKey = "user_info"
)

// LoggingMiddleware 日志中间件
func LoggingMiddleware(logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// 包装 ResponseWriter 以捕获状态码
			wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}

			// 调用下一个处理器
			next.ServeHTTP(wrapped, r)

			// 记录日志
			duration := time.Since(start)
			logger.Info("HTTP request",
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.String("query", r.URL.RawQuery),
				zap.Int("status", wrapped.statusCode),
				zap.Duration("duration", duration),
				zap.String("remote_addr", r.RemoteAddr),
				zap.String("user_agent", r.UserAgent()),
			)
		})
	}
}

// responseWriter 包装 http.ResponseWriter 以捕获状态码
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

// CORSMiddleware CORS 中间件
func CORSMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 简化实现：允许所有来源
			// 生产环境应该根据 allowedOrigins 进行验证
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

			// 处理预检请求
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// JWTAuthMiddleware JWT 认证中间件
func JWTAuthMiddleware(verifier *auth.JWTVerifier, logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := extractToken(r)
			if token == "" {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			// 验证 token
			claims, err := verifier.VerifyToken(token)
			if err != nil {
				logger.Warn("invalid token",
					zap.Error(err),
					zap.String("path", r.URL.Path),
					zap.String("method", r.Method),
				)
				respondWithError(w, http.StatusUnauthorized, "invalid or expired token")
				return
			}

			// 将用户信息存入 context
			ctx := context.WithValue(r.Context(), UserClaimsKey, claims)
			ctx = context.WithValue(ctx, UserInfoKey, claims.ToUserInfo())

			logger.Debug("authenticated request",
				zap.String("user_id", claims.UserID),
				zap.Strings("roles", claims.Roles),
				zap.String("path", r.URL.Path),
			)

			// 继续处理请求
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// OptionalJWTAuthMiddleware 可选的 JWT 认证中间件（token 存在则验证，不存在则跳过）
func OptionalJWTAuthMiddleware(verifier *auth.JWTVerifier, logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 从 Authorization header 提取 token
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				authHeader = r.URL.Query().Get("token")
			}

			// 如果没有 token，直接跳过认证
			if authHeader == "" {
				next.ServeHTTP(w, r)
				return
			}

			// 移除 "Bearer " 前缀
			tokenString := strings.TrimPrefix(authHeader, "Bearer ")

			// 验证 token
			claims, err := verifier.VerifyToken(tokenString)
			if err != nil {
				logger.Warn("invalid token in optional auth",
					zap.Error(err),
					zap.String("path", r.URL.Path),
				)
				// 可选认证模式下，token 无效也继续执行
				next.ServeHTTP(w, r)
				return
			}

			// 将用户信息存入 context
			ctx := context.WithValue(r.Context(), UserClaimsKey, claims)
			ctx = context.WithValue(ctx, UserInfoKey, claims.ToUserInfo())

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// GetUserClaims 从 context 获取用户 claims
func GetUserClaims(ctx context.Context) (*auth.UserClaims, bool) {
	claims, ok := ctx.Value(UserClaimsKey).(*auth.UserClaims)
	return claims, ok
}

// GetUserInfo 从 context 获取用户信息
func GetUserInfo(ctx context.Context) (*auth.UserInfo, bool) {
	userInfo, ok := ctx.Value(UserInfoKey).(*auth.UserInfo)
	return userInfo, ok
}

// respondWithError 返回 JSON 错误响应
func respondWithError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{
		"error": message,
	})
}

// RecoveryMiddleware 恢复中间件，捕获 panic
func RecoveryMiddleware(logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if err := recover(); err != nil {
					logger.Error("panic recovered",
						zap.Any("error", err),
						zap.String("path", r.URL.Path),
						zap.String("method", r.Method),
					)

					w.WriteHeader(http.StatusInternalServerError)
					w.Write([]byte("Internal Server Error"))
				}
			}()

			next.ServeHTTP(w, r)
		})
	}
}

// ChainMiddleware 链式组合多个中间件
func ChainMiddleware(handler http.Handler, middlewares ...func(http.Handler) http.Handler) http.Handler {
	for i := len(middlewares) - 1; i >= 0; i-- {
		handler = middlewares[i](handler)
	}
	return handler
}

// ChiJWTAuthMiddleware 将你的 JWT 中间件适配到 Chi
func ChiJWTAuthMiddleware(verifier *auth.JWTVerifier, logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 你原来的 JWT 验证逻辑
			token := extractToken(r)
			if token == "" {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			claims, err := verifier.VerifyToken(token)
			if err != nil {
				logger.Warn("JWT verification failed", zap.Error(err))
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			// 将用户信息存入 context
			ctx := context.WithValue(r.Context(), UserClaimsKey, claims)
			ctx = context.WithValue(ctx, UserInfoKey, claims.ToUserInfo())

			logger.Debug("authenticated request",
				zap.String("user_id", claims.UserID),
				zap.Strings("roles", claims.Roles),
				zap.String("path", r.URL.Path),
			)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// extractToken 从请求中提取 JWT token
// 支持以下方式：
// 1. Authorization header: "Bearer <token>"
// 2. Query parameter: ?token=<token>
// 3. Cookie: token=<token>
func extractToken(r *http.Request) string {
	// 方法 1: 从 Authorization header 中提取
	// 格式: "Authorization: Bearer <token>"
	authHeader := r.Header.Get("Authorization")
	if authHeader != "" {
		// 检查是否以 "Bearer " 开头
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) == 2 && strings.ToLower(parts[0]) == "bearer" {
			return strings.TrimSpace(parts[1])
		}
	}

	// 方法 2: 从 query parameter 中提取
	// 格式: ?token=<token>
	token := r.URL.Query().Get("token")
	if token != "" {
		return token
	}

	// 方法 3: 从 Cookie 中提取
	// 格式: Cookie: token=<token>
	cookie, err := r.Cookie("token")
	if err == nil && cookie.Value != "" {
		return cookie.Value
	}

	// 未找到 token
	return ""
}
