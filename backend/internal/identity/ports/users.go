package ports

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/intelcron/intelcron/internal/identity/app/command"
	"github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/httpapi/gen"
)

// ListUsers handles GET /api/v1/users.
func (h HTTP) ListUsers(ctx context.Context, req gen.ListUsersRequestObject) (gen.ListUsersResponseObject, error) {
	res, err := h.Users.Handle(ctx, req.Params.Page, req.Params.PageSize)
	if p, ok := invalidField(err); ok {
		return gen.ListUsers400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: p}, nil
	}
	if err != nil {
		return nil, err
	}
	items := make([]gen.User, len(res.Items))
	for i, u := range res.Items {
		items[i] = toUser(u)
	}
	return gen.ListUsers200JSONResponse{Items: items, Page: res.Page, PageSize: res.PageSize, Total: res.Total}, nil
}

// InviteUser handles POST /api/v1/users.
func (h HTTP) InviteUser(ctx context.Context, req gen.InviteUserRequestObject) (gen.InviteUserResponseObject, error) {
	if req.Body == nil {
		return gen.InviteUser400ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusBadRequest, "Send the user's email and role."),
			),
		}, nil
	}
	var name string
	if req.Body.DisplayName != nil {
		name = *req.Body.DisplayName
	}
	issued, err := h.Invite.Handle(ctx, req.Body.Email, name, domain.Role(req.Body.Role))
	if p, ok := invalidField(err); ok {
		return gen.InviteUser400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: p}, nil
	}
	switch {
	case errors.Is(err, domain.ErrEmailTaken):
		return gen.InviteUser409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, domain.ErrEmailTaken.Error()),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.InviteUser201JSONResponse{User: toUser(issued.User), SetupLink: h.setupLink(issued)}, nil
}

// UpdateUser handles PATCH /api/v1/users/{userId}.
func (h HTTP) UpdateUser(ctx context.Context, req gen.UpdateUserRequestObject) (gen.UpdateUserResponseObject, error) {
	var change domain.UserChange
	if req.Body != nil {
		if req.Body.Role != nil {
			r := domain.Role(*req.Body.Role)
			change.Role = &r
		}
		change.Active = req.Body.Active
	}
	u, err := h.Change.Handle(ctx, req.UserID.String(), change)
	if p, ok := invalidField(err); ok {
		return gen.UpdateUser400ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse: p}, nil
	}
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.UpdateUser404ApplicationProblemPlusJSONResponse(problem(http.StatusNotFound, "No such user.")), nil
	case errors.Is(err, domain.ErrLastAdmin):
		return gen.UpdateUser409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, domain.ErrLastAdmin.Error()),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.UpdateUser200JSONResponse(toUser(u)), nil
}

// CreatePasswordSetupLink handles POST /api/v1/users/{userId}/password-setup-links.
func (h HTTP) CreatePasswordSetupLink(
	ctx context.Context,
	req gen.CreatePasswordSetupLinkRequestObject,
) (gen.CreatePasswordSetupLinkResponseObject, error) {
	issued, err := h.NewSetupLink.Handle(ctx, req.UserID.String())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return gen.CreatePasswordSetupLink404ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(
				problem(http.StatusNotFound, "No such user."),
			),
		}, nil
	case errors.Is(err, domain.ErrUserDeactivated):
		return gen.CreatePasswordSetupLink409ApplicationProblemPlusJSONResponse(
			problem(http.StatusConflict, domain.ErrUserDeactivated.Error()),
		), nil
	case err != nil:
		return nil, err
	}
	return gen.CreatePasswordSetupLink201JSONResponse(h.setupLink(issued)), nil
}

// setupLink builds the link the Admin passes on. The token sits in the URL fragment, so browsers never
// send it to a server or put it in a Referer header.
func (h HTTP) setupLink(l command.IssuedLink) gen.PasswordSetupLink {
	return gen.PasswordSetupLink{
		URL:       h.PublicURL + "/setup-password#token=" + l.Token,
		Purpose:   gen.PasswordSetupLinkPurpose(l.Purpose),
		ExpiresAt: l.ExpiresAt.UTC(),
	}
}

func toUser(u domain.User) gen.User {
	id, _ := uuid.Parse(u.ID) // ids come from PostgreSQL uuid columns, so they always parse
	methods := []gen.UserSignInMethods{}
	if u.PasswordSet || u.PasswordHash != "" {
		methods = append(methods, gen.UserSignInMethodsPassword)
	}
	if u.OIDCSubject != "" {
		methods = append(methods, gen.UserSignInMethodsSso)
	}
	return gen.User{
		ID: id, Email: openapi_types.Email(u.Email), DisplayName: u.DisplayName, Role: gen.Role(u.Role),
		Status: gen.UserStatus(u.Status()), SignInMethods: methods, CreatedAt: u.CreatedAt.UTC(),
	}
}

// invalidField turns a domain.InvalidFieldError into a 400 problem with a pointer (ADR-0009).
func invalidField(err error) (gen.ProblemApplicationProblemPlusJSONResponse, bool) {
	var invalid domain.InvalidFieldError
	if !errors.As(err, &invalid) {
		return gen.ProblemApplicationProblemPlusJSONResponse{}, false
	}
	p := problem(http.StatusBadRequest, invalid.Reason)
	p.Errors = &[]struct {
		Detail  string `json:"detail"`
		Pointer string `json:"pointer"`
	}{{Pointer: invalid.Field, Detail: invalid.Reason}}
	return gen.ProblemApplicationProblemPlusJSONResponse(p), true
}
