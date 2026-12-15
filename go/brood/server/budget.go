package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/store"
)

// Даже отчёт без права записи раскрывает имена и расход чужих роёв.
func (s *Server) handleProjectBudget(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(w, r)
	if !ok {
		return
	}
	if !user.IsAdmin {
		writeDetail(w, 403, "administrator access required")
		return
	}
	var limit *int64
	if r.Method == http.MethodPut {
		var body struct {
			Limit json.RawMessage `json:"limit"`
		}
		if !decodeAccessBody(w, r, &body) {
			return
		}
		if string(body.Limit) != "null" {
			var text string
			if json.Unmarshal(body.Limit, &text) != nil || !capacityDecimal.MatchString(text) {
				writeDetail(w, 400, "budget unchanged; set limit to a nonnegative decimal string or null for unlimited")
				return
			}
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				writeDetail(w, 400, "budget unchanged; choose a smaller token limit")
				return
			}
			limit = &n
		}
	}
	id := r.PathValue("id")
	var report store.BudgetReport
	err := s.store.WithTx(r.Context(), func(ctx context.Context) error {
		if !s.freshAdmin(ctx, user.ID) {
			return app.ErrNotAllowed
		}
		if r.Method == http.MethodPut {
			if err := s.store.SetProjectBudget(ctx, id, limit); err != nil {
				return err
			}
		}
		var err error
		report, err = s.store.ProjectBudget(ctx, id)
		return err
	})
	if err != nil {
		apiError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, report)
}
