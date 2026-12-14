package keycloak

import (
	"context"
	"strings"
	"sync"
	"time"

	"sambhav-support-chat/internal/core"
	"sambhav-support-chat/internal/security"

	"github.com/Nerzal/gocloak/v13"
)

// UpdateUserRequest represents a payload to update a user's attributes, status, or role in Keycloak.
type UpdateUserRequest struct {
	Name    *string `json:"name"`
	Email   *string `json:"email"`
	Phone   *string `json:"phone"`
	Status  *string `json:"status"`
	Role    *string `json:"role"`
	Picture *string `json:"picture"`
	Image   *string `json:"image"`
}

// EffectivePicture returns the non-empty picture URL from either picture or image fields.
func (r *UpdateUserRequest) EffectivePicture() *string {
	if r == nil {
		return nil
	}
	if r.Picture != nil && strings.TrimSpace(*r.Picture) != "" {
		return r.Picture
	}
	if r.Image != nil && strings.TrimSpace(*r.Image) != "" {
		return r.Image
	}
	return nil
}

// UpdateUserRoleRequest represents a payload to update a user's realm role in Keycloak.
type UpdateUserRoleRequest struct {
	Role  string   `json:"role"`
	Roles []string `json:"roles"`
}

// EffectiveRole returns the target role name from either Role or Roles[0].
func (r *UpdateUserRoleRequest) EffectiveRole() string {
	if r == nil {
		return ""
	}
	if trimmed := strings.TrimSpace(r.Role); trimmed != "" {
		return strings.ToUpper(trimmed)
	}
	for _, role := range r.Roles {
		if trimmed := strings.TrimSpace(role); trimmed != "" {
			return strings.ToUpper(trimmed)
		}
	}
	return ""
}

// UserItemResponse represents a single user entry returned when listing users from Keycloak.
type UserItemResponse struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Email         string   `json:"email"`
	Picture       string   `json:"picture"`
	Role          string   `json:"role"`
	Roles         []string `json:"roles"`
	Status        string   `json:"status"`
	Phone         *string  `json:"phone"`
	EmailVerified bool     `json:"email_verified"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
}

// UserDetailResponse represents the detailed Keycloak user profile.
type UserDetailResponse struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Email         string   `json:"email"`
	Picture       string   `json:"picture"`
	Role          string   `json:"role"`
	Roles         []string `json:"roles"`
	Status        string   `json:"status"`
	Phone         *string  `json:"phone"`
	EmailVerified bool     `json:"email_verified"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
}

// UserListResponse represents a paginated list of Keycloak users.
type UserListResponse struct {
	Users      []UserItemResponse `json:"users"`
	Total      int64              `json:"total"`
	Limit      int                `json:"limit"`
	Offset     int                `json:"offset"`
	NextOffset *int               `json:"next_offset"`
	HasNext    bool               `json:"has_next"`
}

func (p *Provider) getAdminTokenAndClient(ctx context.Context) (string, *gocloak.GoCloak, string, error) {
	if p.serviceAccount == nil {
		return "", nil, "", core.NewInternalError("Keycloak service account manager not initialized", "")
	}
	realm := p.serviceAccount.Realm(ctx)
	token, err := p.serviceAccount.GetServiceAccountToken(ctx, realm)
	if err != nil {
		return "", nil, "", core.NewInternalError("Failed to authenticate Keycloak service account", err.Error())
	}
	return token, p.serviceAccount.Client(), realm, nil
}

// GetUserDetail fetches a user by ID from Keycloak and maps it to UserDetailResponse.
func (p *Provider) GetUserDetail(ctx context.Context, id string) (*UserDetailResponse, error) {
	token, client, realm, err := p.getAdminTokenAndClient(ctx)
	if err != nil {
		return nil, err
	}

	trimmedID := strings.TrimSpace(id)
	u, err := client.GetUserByID(ctx, token, realm, trimmedID)
	if err != nil || u == nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		return nil, core.NewNotFoundError("User not found in Keycloak: " + errMsg)
	}

	if u.RealmRoles == nil {
		if realmRoles, rErr := client.GetRealmRolesByUserID(ctx, token, realm, trimmedID); rErr == nil && len(realmRoles) > 0 {
			roleNames := make([]string, 0, len(realmRoles))
			for _, rr := range realmRoles {
				if rr != nil && rr.Name != nil && !isKeycloakSystemRole(*rr.Name) {
					roleNames = append(roleNames, *rr.Name)
				}
			}
			u.RealmRoles = &roleNames
		}
	}

	dto := MapKeycloakUserToDetail(u)
	return &dto, nil
}

// ListUsers queries Keycloak for a paginated and filtered list of users.
func (p *Provider) ListUsers(ctx context.Context, limit, offset int, search string, statuses []string) (*UserListResponse, error) {
	limit, offset = core.ClampPagination(limit, offset)

	token, client, realm, err := p.getAdminTokenAndClient(ctx)
	if err != nil {
		return nil, err
	}

	params := gocloak.GetUsersParams{
		First: gocloak.IntP(offset),
		Max:   gocloak.IntP(limit),
	}
	countParams := gocloak.GetUsersParams{}

	if trimmedSearch := strings.TrimSpace(search); trimmedSearch != "" {
		params.Search = gocloak.StringP(trimmedSearch)
		countParams.Search = gocloak.StringP(trimmedSearch)
	}

	var wantActive, wantInactive bool
	for _, rawSt := range statuses {
		st := strings.ToUpper(strings.TrimSpace(rawSt))
		if st == "ACTIVE" || st == "ENABLED" {
			wantActive = true
		} else if st == "INACTIVE" || st == "DISABLED" {
			wantInactive = true
		}
	}
	if wantActive && !wantInactive {
		params.Enabled = gocloak.BoolP(true)
		countParams.Enabled = gocloak.BoolP(true)
	} else if wantInactive && !wantActive {
		params.Enabled = gocloak.BoolP(false)
		countParams.Enabled = gocloak.BoolP(false)
	}

	users, err := client.GetUsers(ctx, token, realm, params)
	if err != nil {
		return nil, core.NewInternalError("Failed to list users from Keycloak", err.Error())
	}

	totalCount, countErr := client.GetUserCount(ctx, token, realm, countParams)
	if countErr != nil {
		return nil, core.NewInternalError("Failed to count users from Keycloak", countErr.Error())
	}
	total := int64(totalCount)

	userRolesMap := make([][]string, len(users))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for i, u := range users {
		if u == nil || u.ID == nil {
			continue
		}
		uid := strings.TrimSpace(*u.ID)
		metaKey := realm + ":" + uid
		if val, ok := p.userMetaCache.Load(metaKey); ok {
			if cached, ok := val.(cachedUserMeta); ok && time.Now().Before(cached.expiresAt) {
				userRolesMap[i] = cached.roles
				continue
			}
		}
		if u.RealmRoles != nil {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, userID, key string) {
			defer wg.Done()
			defer func() { <-sem }()
			subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			var rNames []string
			rRoles, rErr := client.GetRealmRolesByUserID(subCtx, token, realm, userID)
			if rErr == nil && len(rRoles) > 0 {
				for _, rr := range rRoles {
					if rr != nil && rr.Name != nil && !isKeycloakSystemRole(*rr.Name) {
						rNames = append(rNames, *rr.Name)
					}
				}
				userRolesMap[idx] = rNames
			}
			p.userMetaCache.Store(key, cachedUserMeta{
				roles:     rNames,
				expiresAt: time.Now().Add(30 * time.Second),
			})
		}(i, uid, metaKey)
	}
	wg.Wait()

	items := make([]UserItemResponse, 0, len(users))
	for i, u := range users {
		if u == nil {
			continue
		}
		if roles := userRolesMap[i]; len(roles) > 0 {
			u.RealmRoles = &roles
		}
		detail := MapKeycloakUserToDetail(u)
		items = append(items, UserItemResponse(detail))
	}

	nextOffsetPtr, hasNext := core.ComputeNextPage(offset, limit, total)

	return &UserListResponse{
		Users:      items,
		Total:      total,
		Limit:      limit,
		Offset:     offset,
		NextOffset: nextOffsetPtr,
		HasNext:    hasNext,
	}, nil
}

// assertCallerCanManageTarget verifies the authenticated caller outranks or matches the target user's highest role.
func (p *Provider) assertCallerCanManageTarget(ctx context.Context, token string, client *gocloak.GoCloak, realm, targetID string, targetUser *gocloak.User) error {
	caller, ok := security.PrincipalFromContext(ctx)
	if !ok || !caller.IsAuthenticated() {
		return nil
	}
	if caller.UserID == targetID {
		return nil
	}

	callerRank := principalRank(caller)
	targetRank := 0

	if targetUser != nil {
		if targetUser.Attributes != nil {
			if roles, exists := (*targetUser.Attributes)["role"]; exists && len(roles) > 0 {
				if rk := roleRank(roles[0]); rk > targetRank {
					targetRank = rk
				}
			}
		}
		if targetUser.RealmRoles != nil {
			for _, r := range *targetUser.RealmRoles {
				if rk := roleRank(r); rk > targetRank {
					targetRank = rk
				}
			}
		}
	}

	if realmRoles, err := client.GetRealmRolesByUserID(ctx, token, realm, targetID); err == nil {
		for _, rr := range realmRoles {
			if rr != nil && rr.Name != nil {
				if rk := roleRank(*rr.Name); rk > targetRank {
					targetRank = rk
				}
			}
		}
	} else if targetUser == nil || targetUser.RealmRoles == nil {
		return core.NewInternalError("Failed to verify target user roles in Keycloak", err.Error())
	}

	if targetRank > callerRank {
		return core.NewForbiddenError("Insufficient privilege to modify a higher-privileged user")
	}
	return nil
}

// UpdateUser updates a user's profile attributes, status, and role directly in Keycloak.
func (p *Provider) UpdateUser(ctx context.Context, id string, req UpdateUserRequest, isAdmin bool) (*UserDetailResponse, error) {
	token, client, realm, err := p.getAdminTokenAndClient(ctx)
	if err != nil {
		return nil, err
	}

	u, err := client.GetUserByID(ctx, token, realm, id)
	if err != nil || u == nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		return nil, core.NewNotFoundError("User not found in Keycloak: " + errMsg)
	}

	if err := p.assertCallerCanManageTarget(ctx, token, client, realm, id, u); err != nil {
		return nil, err
	}

	attrs := make(map[string][]string)
	if u.Attributes != nil {
		for k, v := range *u.Attributes {
			attrs[k] = v
		}
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		fullName := strings.TrimSpace(*req.Name)
		parts := strings.Fields(fullName)
		if len(parts) > 1 {
			firstName := parts[0]
			lastName := strings.Join(parts[1:], " ")
			u.FirstName = &firstName
			u.LastName = &lastName
		} else {
			empty := ""
			u.FirstName = &fullName
			u.LastName = &empty
		}
		attrs["name"] = []string{fullName}
	}

	if req.Email != nil && strings.TrimSpace(*req.Email) != "" && isAdmin {
		email := strings.TrimSpace(*req.Email)
		u.Email = &email
		u.EmailVerified = gocloak.BoolP(true)
	}

	if req.Phone != nil {
		if trimmed := strings.TrimSpace(*req.Phone); trimmed != "" {
			attrs["phone"] = []string{trimmed}
		} else {
			delete(attrs, "phone")
			delete(attrs, "phoneNumber")
			delete(attrs, "phone_number")
			delete(attrs, "mobile")
		}
	}

	if effPic := req.EffectivePicture(); effPic != nil && strings.TrimSpace(*effPic) != "" {
		attrs["picture"] = []string{strings.TrimSpace(*effPic)}
	}

	if req.Status != nil && isAdmin {
		st := strings.ToUpper(strings.TrimSpace(*req.Status))
		if st == "ACTIVE" || st == "ENABLED" {
			u.Enabled = gocloak.BoolP(true)
		} else if st == "INACTIVE" || st == "DISABLED" {
			u.Enabled = gocloak.BoolP(false)
		}
	}

	if req.Role != nil && strings.TrimSpace(*req.Role) != "" && isAdmin {
		targetRole := strings.ToUpper(strings.TrimSpace(*req.Role))
		if err := p.syncUserRealmRole(ctx, token, client, realm, id, targetRole); err != nil {
			return nil, err
		}
		attrs["role"] = []string{targetRole}
	}

	u.Attributes = &attrs

	if err := client.UpdateUser(ctx, token, realm, *u); err != nil {
		return nil, core.NewInternalError("Failed to update user in Keycloak", err.Error())
	}

	p.userMetaCache.Delete(realm + ":" + strings.TrimSpace(id))
	return p.GetUserDetail(ctx, id)
}

// UpdateUserRealmRole updates a user's realm role assignment in Keycloak.
func (p *Provider) UpdateUserRealmRole(ctx context.Context, id string, roleName string) (*UserDetailResponse, error) {
	trimmedID := strings.TrimSpace(id)
	targetRole := strings.ToUpper(strings.TrimSpace(roleName))
	if trimmedID == "" {
		return nil, core.NewValidationError("User ID is required", "")
	}
	if targetRole == "" {
		return nil, core.NewValidationError("Role is required", "")
	}

	token, client, realm, err := p.getAdminTokenAndClient(ctx)
	if err != nil {
		return nil, err
	}

	u, err := client.GetUserByID(ctx, token, realm, trimmedID)
	if err != nil || u == nil {
		errMsg := ""
		if err != nil {
			errMsg = err.Error()
		}
		return nil, core.NewNotFoundError("User not found in Keycloak: " + errMsg)
	}

	if err := p.assertCallerCanManageTarget(ctx, token, client, realm, trimmedID, u); err != nil {
		return nil, err
	}

	if err := p.syncUserRealmRole(ctx, token, client, realm, trimmedID, targetRole); err != nil {
		return nil, err
	}

	attrs := make(map[string][]string)
	if u.Attributes != nil {
		for k, v := range *u.Attributes {
			attrs[k] = v
		}
	}
	attrs["role"] = []string{targetRole}
	u.Attributes = &attrs

	if err := client.UpdateUser(ctx, token, realm, *u); err != nil {
		return nil, core.NewInternalError("Failed to update user role attribute in Keycloak", err.Error())
	}

	p.userMetaCache.Delete(realm + ":" + trimmedID)
	return p.GetUserDetail(ctx, trimmedID)
}

func (p *Provider) syncUserRealmRole(ctx context.Context, token string, client *gocloak.GoCloak, realm, userID, targetRole string) error {
	roleToAssign, err := client.GetRealmRole(ctx, token, realm, targetRole)
	if err != nil || roleToAssign == nil {
		roleToAssign, err = client.GetRealmRole(ctx, token, realm, strings.ToLower(targetRole))
		if err != nil || roleToAssign == nil {
			errMsg := ""
			if err != nil {
				errMsg = err.Error()
			}
			return core.NewNotFoundError("Realm role '" + targetRole + "' not found in Keycloak: " + errMsg)
		}
	}

	existingRoles, existingErr := client.GetRealmRolesByUserID(ctx, token, realm, userID)

	// Add the target role before removing previous roles so a failed write never strips all access.
	if err := client.AddRealmRoleToUser(ctx, token, realm, userID, []gocloak.Role{*roleToAssign}); err != nil {
		return core.NewInternalError("Failed to assign realm role to user in Keycloak", err.Error())
	}

	if existingErr == nil && len(existingRoles) > 0 {
		var rolesToRemove []gocloak.Role
		for _, r := range existingRoles {
			if r == nil || r.Name == nil {
				continue
			}
			upper := strings.ToUpper(strings.TrimSpace(*r.Name))
			if roleRank(upper) > 0 && upper != targetRole {
				rolesToRemove = append(rolesToRemove, *r)
			}
		}
		if len(rolesToRemove) > 0 {
			if delErr := client.DeleteRealmRoleFromUser(ctx, token, realm, userID, rolesToRemove); delErr != nil {
				return core.NewInternalError("Failed to remove previous realm role from user in Keycloak", delErr.Error())
			}
		}
	}

	return nil
}

// DeleteUser permanently deletes a user from Keycloak.
func (p *Provider) DeleteUser(ctx context.Context, id string) error {
	token, client, realm, err := p.getAdminTokenAndClient(ctx)
	if err != nil {
		return err
	}

	trimmedID := strings.TrimSpace(id)
	if caller, ok := security.PrincipalFromContext(ctx); ok && caller.IsAuthenticated() {
		u, uErr := client.GetUserByID(ctx, token, realm, trimmedID)
		if uErr != nil || u == nil {
			errMsg := ""
			if uErr != nil {
				errMsg = uErr.Error()
			}
			return core.NewNotFoundError("User not found in Keycloak: " + errMsg)
		}
		if err := p.assertCallerCanManageTarget(ctx, token, client, realm, trimmedID, u); err != nil {
			return err
		}
	}

	if err := client.DeleteUser(ctx, token, realm, trimmedID); err != nil {
		return core.NewInternalError("Failed to delete user in Keycloak", err.Error())
	}
	p.userMetaCache.Delete(realm + ":" + trimmedID)
	return nil
}

// MapKeycloakUserToDetail converts a gocloak.User representation into a UserDetailResponse.
func MapKeycloakUserToDetail(u *gocloak.User) UserDetailResponse {
	if u == nil {
		return UserDetailResponse{}
	}

	id := derefString(u.ID)
	email := derefString(u.Email)
	username := derefString(u.Username)
	firstName := derefString(u.FirstName)
	lastName := derefString(u.LastName)
	emailVerified := u.EmailVerified != nil && *u.EmailVerified

	name := strings.TrimSpace(firstName + " " + lastName)
	var picture string
	var phonePtr *string
	var role string
	var attrRole string

	if u.Attributes != nil {
		attrs := *u.Attributes
		if name == "" {
			if names, ok := attrs["name"]; ok && len(names) > 0 && strings.TrimSpace(names[0]) != "" {
				name = strings.TrimSpace(names[0])
			}
		}
		for _, picKey := range []string{"picture", "avatar", "profile_picture"} {
			if pics, ok := attrs[picKey]; ok && len(pics) > 0 && strings.TrimSpace(pics[0]) != "" {
				picture = strings.TrimSpace(pics[0])
				break
			}
		}
		for _, phoneKey := range []string{"phone", "phoneNumber", "phone_number", "mobile"} {
			if phones, ok := attrs[phoneKey]; ok && len(phones) > 0 && strings.TrimSpace(phones[0]) != "" {
				p := strings.TrimSpace(phones[0])
				phonePtr = &p
				break
			}
		}
		if roles, ok := attrs["role"]; ok && len(roles) > 0 && strings.TrimSpace(roles[0]) != "" {
			attrRole = strings.ToUpper(strings.TrimSpace(roles[0]))
		}
	}

	var assignedRoles []string
	if u.RealmRoles != nil {
		for _, r := range *u.RealmRoles {
			trimmed := strings.TrimSpace(r)
			if trimmed != "" && !isKeycloakSystemRole(trimmed) {
				assignedRoles = append(assignedRoles, trimmed)
			}
		}
	}

	priorityRoles := []string{"DEVELOPER", "ADMIN", "USER", "GUEST"}
	for _, target := range priorityRoles {
		for _, candidate := range assignedRoles {
			if strings.EqualFold(candidate, target) {
				role = target
				break
			}
		}
		if role != "" {
			break
		}
	}

	if role == "" && len(assignedRoles) > 0 {
		role = strings.ToUpper(assignedRoles[0])
	}
	if role == "" && attrRole != "" {
		role = attrRole
	}
	if role == "" {
		role = "USER"
	}
	if len(assignedRoles) == 0 {
		assignedRoles = []string{role}
	}
	if name == "" {
		name = username
	}

	status := "ACTIVE"
	if u.Enabled != nil && !*u.Enabled {
		status = "INACTIVE"
	}

	var createdAt string
	if u.CreatedTimestamp != nil && *u.CreatedTimestamp > 0 {
		createdAt = time.UnixMilli(*u.CreatedTimestamp).UTC().Format(time.RFC3339)
	}

	return UserDetailResponse{
		ID:            id,
		Name:          name,
		Email:         email,
		Picture:       picture,
		Role:          role,
		Roles:         assignedRoles,
		Status:        status,
		Phone:         phonePtr,
		EmailVerified: emailVerified,
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// roleRank maps application realm roles to numerical hierarchy levels.
// Customize this list to match your application's Keycloak realm roles.
func roleRank(role string) int {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "DEVELOPER":
		return 4
	case "ADMIN":
		return 3
	case "USER":
		return 2
	case "GUEST":
		return 1
	default:
		return 0
	}
}

func principalRank(p security.Principal) int {
	rank := roleRank(p.Role)
	for _, r := range p.Roles {
		if rk := roleRank(r); rk > rank {
			rank = rk
		}
	}
	return rank
}

// CanAssignRole reports whether the caller principal has sufficient role rank to assign targetRole.
func CanAssignRole(caller security.Principal, targetRole string) bool {
	targetRank := roleRank(targetRole)
	if targetRank == 0 {
		return false
	}
	return targetRank <= principalRank(caller)
}
