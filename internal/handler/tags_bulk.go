package handler

import (
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/web/views"
	"go.uber.org/zap"
)

// DeleteTags deletes the selected tags (bulkIDs) after the undo delay,
// their transactions staying, untagged.
func (h Handler) DeleteTags(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return nil, err
	}
	l := logger.FromCtx(r.Context())
	for _, id := range ids {
		if err := h.repo.DeleteTag(r.Context(), id); err != nil {
			l.Error("deleting tag", zap.Error(err), zap.String("tag_id", id))
			return nil, err
		}
	}
	l.Info("deleted tags", zap.Int("count", len(ids)))
	return bulkDeleted(w, hxEvents{views.TagsChangedEvent: map[string]any{}}, nil, "", nil)
}

// BulkEditTags archives (archived=1) or unarchives (0) the selected tags,
// the list re-rendered.
func (h Handler) BulkEditTags(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ids, err := bulkIDs(r)
	if err != nil {
		return bulkNotice(w, respMsg(err))
	}
	if !r.PostForm.Has("archived") {
		return bulkNotice(w, errBulkNoChange.Message)
	}
	archived := r.PostForm.Get("archived") == "1"
	l := logger.FromCtx(r.Context())
	for _, id := range ids {
		if err := h.repo.SetTagArchived(r.Context(), id, archived); err != nil {
			l.Error("archiving tag", zap.Error(err), zap.String("tag_id", id))
			return nil, err
		}
	}
	l.Info("archived tags", zap.Int("count", len(ids)), zap.Bool("archived", archived))
	return bulkAnswer(w, hxEvents{views.TagsChangedEvent: map[string]any{}}.doneMsg(bulkArchivedMsg(len(ids), archived, "tag", "tags")), nil)
}

// bulkArchivedMsg tells how many got archived or unarchived.
func bulkArchivedMsg(n int, archived bool, one, many string) string {
	noun := many
	if n == 1 {
		noun = one
	}
	if archived {
		return "Archived " + strconv.Itoa(n) + " " + noun
	}
	return "Unarchived " + strconv.Itoa(n) + " " + noun
}
