package auth

import (
	"errors"
	"fmt"
)

var (
	ErrUnauthorized      = errors.New("unauthorized: no user information")
	ErrPermissionDenied  = errors.New("permission denied")
	ErrProjectNotFound   = errors.New("project not found in user permissions")
	ErrInsufficientPerms = errors.New("insufficient permissions for this operation")
)

// PermissionChecker 权限检查器
type PermissionChecker struct{}

// NewPermissionChecker 创建权限检查器
func NewPermissionChecker() *PermissionChecker {
	return &PermissionChecker{}
}

// CheckProjectRead 检查项目读权限
func (p *PermissionChecker) CheckProjectRead(userInfo *UserInfo, projectID string) error {
	if userInfo == nil {
		return ErrUnauthorized
	}

	// 检查用户是否有该项目的权限
	perm, exists := userInfo.Permissions[projectID]
	if !exists {
		return fmt.Errorf("%w: project %s", ErrProjectNotFound, projectID)
	}

	// 检查读权限
	if !perm.Read {
		return fmt.Errorf("%w: read access required for project %s", ErrInsufficientPerms, projectID)
	}

	return nil
}

// CheckProjectWrite 检查项目写权限
func (p *PermissionChecker) CheckProjectWrite(userInfo *UserInfo, projectID string) error {
	if userInfo == nil {
		return ErrUnauthorized
	}

	// 检查用户是否有该项目的权限
	perm, exists := userInfo.Permissions[projectID]
	if !exists {
		return fmt.Errorf("%w: project %s", ErrProjectNotFound, projectID)
	}

	// 检查写权限
	if !perm.Write {
		return fmt.Errorf("%w: write access required for project %s", ErrInsufficientPerms, projectID)
	}

	return nil
}

// CheckProjectDelete 检查项目删除权限
func (p *PermissionChecker) CheckProjectDelete(userInfo *UserInfo, projectID string) error {
	if userInfo == nil {
		return ErrUnauthorized
	}

	// 检查用户是否有该项目的权限
	perm, exists := userInfo.Permissions[projectID]
	if !exists {
		return fmt.Errorf("%w: project %s", ErrProjectNotFound, projectID)
	}

	// 检查删除权限
	if !perm.Delete {
		return fmt.Errorf("%w: delete access required for project %s", ErrInsufficientPerms, projectID)
	}

	return nil
}

// CheckProjectManage 检查项目管理权限
func (p *PermissionChecker) CheckProjectManage(userInfo *UserInfo, projectID string) error {
	if userInfo == nil {
		return ErrUnauthorized
	}

	// 检查用户是否有该项目的权限
	perm, exists := userInfo.Permissions[projectID]
	if !exists {
		return fmt.Errorf("%w: project %s", ErrProjectNotFound, projectID)
	}

	// 检查管理权限
	if !perm.Manage {
		return fmt.Errorf("%w: manage access required for project %s", ErrInsufficientPerms, projectID)
	}

	return nil
}

// HasRole 检查用户是否有特定角色
func (p *PermissionChecker) HasRole(userInfo *UserInfo, role string) bool {
	if userInfo == nil {
		return false
	}

	for _, r := range userInfo.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// IsAdmin 检查用户是否是管理员
func (p *PermissionChecker) IsAdmin(userInfo *UserInfo) bool {
	return p.HasRole(userInfo, "admin") || p.HasRole(userInfo, "system_admin")
}

// CanAccessProject 检查用户是否可以访问项目（任何权限）
func (p *PermissionChecker) CanAccessProject(userInfo *UserInfo, projectID string) bool {
	if userInfo == nil {
		return false
	}

	// 管理员可以访问所有项目
	if p.IsAdmin(userInfo) {
		return true
	}

	// 检查用户是否在项目列表中
	for _, proj := range userInfo.Projects {
		if proj == projectID {
			return true
		}
	}

	// 检查权限映射
	_, exists := userInfo.Permissions[projectID]
	return exists
}

// GetProjectPermission 获取用户在项目中的权限
func (p *PermissionChecker) GetProjectPermission(userInfo *UserInfo, projectID string) (*ProjectPermission, error) {
	if userInfo == nil {
		return nil, ErrUnauthorized
	}

	// 管理员拥有所有权限
	if p.IsAdmin(userInfo) {
		return &ProjectPermission{
			Read:   true,
			Write:  true,
			Delete: true,
			Manage: true,
		}, nil
	}

	// 获取用户的项目权限
	perm, exists := userInfo.Permissions[projectID]
	if !exists {
		return nil, fmt.Errorf("%w: project %s", ErrProjectNotFound, projectID)
	}

	return &perm, nil
}

// CheckFileOperation 检查文件操作权限
func (p *PermissionChecker) CheckFileOperation(userInfo *UserInfo, projectID string, operation FileOperation) error {
	if userInfo == nil {
		return ErrUnauthorized
	}

	// 管理员拥有所有权限
	if p.IsAdmin(userInfo) {
		return nil
	}

	// 根据操作类型检查相应权限
	switch operation {
	case FileOpRead, FileOpDownload, FileOpStat, FileOpList:
		return p.CheckProjectRead(userInfo, projectID)
	case FileOpWrite, FileOpUpload, FileOpCopy, FileOpMove:
		return p.CheckProjectWrite(userInfo, projectID)
	case FileOpDelete:
		return p.CheckProjectDelete(userInfo, projectID)
	default:
		return fmt.Errorf("unknown file operation: %v", operation)
	}
}

// FileOperation 文件操作类型
type FileOperation string

const (
	FileOpRead     FileOperation = "read"
	FileOpWrite    FileOperation = "write"
	FileOpDelete   FileOperation = "delete"
	FileOpDownload FileOperation = "download"
	FileOpUpload   FileOperation = "upload"
	FileOpCopy     FileOperation = "copy"
	FileOpMove     FileOperation = "move"
	FileOpStat     FileOperation = "stat"
	FileOpList     FileOperation = "list"
)
