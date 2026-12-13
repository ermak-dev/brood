package server

import (
	"errors"
	"net/http"

	"brood.dev/go/brood/store"
)

func (s *Server) handleMemberList(w http.ResponseWriter, r *http.Request) {
	_, id, ok := s.projectViewer(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetProject(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeDetail(w, http.StatusNotFound, "project not found")
		return
	} else if err != nil {
		apiError(w, r, err)
		return
	}
	members, err := s.store.MembersOf(r.Context(), id)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, publicUserRows(members))
}
