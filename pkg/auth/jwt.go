package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// JWTVerifier JWT 验证器
type JWTVerifier struct {
	secret   []byte
	issuer   string
	audience string
}

// NewJWTVerifier 创建 JWT 验证器
func NewJWTVerifier(secret, issuer, audience string) *JWTVerifier {
	return &JWTVerifier{
		secret:   []byte(secret),
		issuer:   issuer,
		audience: audience,
	}
}

// UserClaims JWT claims 结构
type UserClaims struct {
	UserID      string              `json:"user_id"`
	Roles       []string            `json:"roles"`
	Projects    []string            `json:"projects"`
	Permissions map[string]ProjectPermission `json:"permissions"`
	jwt.RegisteredClaims
}

// ProjectPermission 项目权限
type ProjectPermission struct {
	Read   bool `json:"read"`
	Write  bool `json:"write"`
	Delete bool `json:"delete"`
	Manage bool `json:"manage"`
}

// VerifyToken 验证 JWT token
func (v *JWTVerifier) VerifyToken(tokenString string) (*UserClaims, error) {
	// 解析 token
	token, err := jwt.ParseWithClaims(tokenString, &UserClaims{}, func(token *jwt.Token) (interface{}, error) {
		// 验证签名算法
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return v.secret, nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to parse token: %w", err)
	}

	// 提取 claims
	claims, ok := token.Claims.(*UserClaims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}

	// 验证 issuer
	if v.issuer != "" && claims.Issuer != v.issuer {
		return nil, fmt.Errorf("invalid issuer: expected %s, got %s", v.issuer, claims.Issuer)
	}

	// 验证 audience（可选）
	if v.audience != "" {
		validAudience := false
		for _, aud := range claims.Audience {
			if aud == v.audience {
				validAudience = true
				break
			}
		}
		if !validAudience {
			return nil, fmt.Errorf("invalid audience: %v", claims.Audience)
		}
	}

	// 验证过期时间
	if claims.ExpiresAt != nil && claims.ExpiresAt.Time.Before(time.Now()) {
		return nil, errors.New("token expired")
	}

	return claims, nil
}

// UserInfo 用户信息（从 claims 提取）
type UserInfo struct {
	UserID      string
	Roles       []string
	Projects    []string
	Permissions map[string]ProjectPermission
}

// ToUserInfo 将 claims 转换为 UserInfo
func (c *UserClaims) ToUserInfo() *UserInfo {
	return &UserInfo{
		UserID:      c.UserID,
		Roles:       c.Roles,
		Projects:    c.Projects,
		Permissions: c.Permissions,
	}
}
