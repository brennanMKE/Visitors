package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/brennanMKE/Visitors/internal/access"
	"github.com/brennanMKE/Visitors/internal/auth"
)

// maxBody caps request bodies: a grant list for every report of every site
// is still well under this.
const maxBody = 256 << 10

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		auth.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return false
	}
	return true
}

// storeError maps access errors to responses; anything else is logged as a 500.
func (s *Server) storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, access.ErrNotFound):
		auth.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	case errors.Is(err, access.ErrInvalidGrant):
		auth.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, access.ErrInvite):
		auth.WriteJSON(w, http.StatusGone, map[string]string{"error": err.Error()})
	default:
		s.Log.Error("access store", "err", err)
		auth.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save the change"})
	}
}

// inviteView is an invite as the admin sees it: no token hash.
type inviteView struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	Reports   []string  `json:"reports"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Expired   bool      `json:"expired"`
}

func (s *Server) viewInvite(inv access.Invite) inviteView {
	return inviteView{
		ID: inv.ID, Label: inv.Label, Reports: inv.Reports,
		CreatedAt: inv.CreatedAt, ExpiresAt: inv.ExpiresAt,
		Expired: !s.now().Before(inv.ExpiresAt),
	}
}

func (s *Server) adminAccess(w http.ResponseWriter, _ *http.Request) {
	invites := []inviteView{}
	for _, inv := range s.Access.Invites() {
		invites = append(invites, s.viewInvite(inv))
	}
	auth.WriteJSON(w, http.StatusOK, map[string]any{
		"readers": s.Access.Readers(),
		"invites": invites,
	})
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label   string   `json:"label"`
		Reports []string `json:"reports"`
	}
	if !decode(w, r, &body) {
		return
	}
	inv, token, err := s.Access.CreateInvite(body.Label, body.Reports, s.now())
	if err != nil {
		s.storeError(w, err)
		return
	}
	s.Log.Info("invite created", "id", inv.ID, "label", inv.Label, "reports", len(inv.Reports))
	// The token appears only here; the store keeps its hash.
	auth.WriteJSON(w, http.StatusCreated, map[string]any{
		"invite": s.viewInvite(inv),
		"url":    s.BaseURL + "/invite/" + token,
	})
}

func (s *Server) revokeInvite(w http.ResponseWriter, r *http.Request) {
	if err := s.Access.RevokeInvite(r.PathValue("id")); err != nil {
		s.storeError(w, err)
		return
	}
	s.Log.Info("invite revoked", "id", r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setReaderReports(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reports []string `json:"reports"`
	}
	if !decode(w, r, &body) {
		return
	}
	reader, err := s.Access.SetReports(r.PathValue("sub"), body.Reports)
	if err != nil {
		s.storeError(w, err)
		return
	}
	s.Log.Info("reader reports set", "sub", reader.Sub, "reports", len(reader.Reports))
	auth.WriteJSON(w, http.StatusOK, reader)
}

func (s *Server) removeReader(w http.ResponseWriter, r *http.Request) {
	if err := s.Access.RemoveReader(r.PathValue("sub")); err != nil {
		s.storeError(w, err)
		return
	}
	s.Log.Info("reader removed", "sub", r.PathValue("sub"))
	w.WriteHeader(http.StatusNoContent)
}

// acceptInvite redeems an invite for the signed-in account. The admin already
// reads everything and is refused, so their click can't use up someone's link.
func (s *Server) acceptInvite(w http.ResponseWriter, r *http.Request) {
	id, _ := s.Guard.Identity(r)
	if s.Access == nil {
		auth.WriteJSON(w, http.StatusNotImplemented, map[string]string{"error": "invites are off"})
		return
	}
	if s.role(id.Subject) == RoleAdmin {
		auth.WriteJSON(w, http.StatusConflict, map[string]string{"error": "you're the admin and can already read every report; this link is for someone else"})
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &body) {
		return
	}
	reader, err := s.Access.Accept(body.Token, id.Subject, id.Email, id.Name, s.now())
	if err != nil {
		s.storeError(w, err)
		return
	}
	s.Log.Info("invite accepted", "sub", reader.Sub, "reports", len(reader.Reports))
	auth.WriteJSON(w, http.StatusOK, reader)
}
