package workitems

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// MountExtras registers labels, comments and relations.
func (s *Service) MountExtras(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}

	r.Get("/projects/{ref}/labels", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.ListLabels(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/projects/{ref}/labels", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ Name, Color string }
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		l, err := s.CreateLabel(r.Context(), actor(r), ref(r), in.Name, in.Color)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, l)
		return nil
	}))
	r.Patch("/projects/{ref}/labels/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		lid, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			Name  *string `json:"name"`
			Color *string `json:"color"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		l, err := s.UpdateLabel(r.Context(), actor(r), ref(r), lid, in.Name, in.Color)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, l)
		return nil
	}))
	r.Delete("/projects/{ref}/labels/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		lid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteLabel(r.Context(), actor(r), ref(r), lid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	item := "/projects/{ref}/work-items/{seq}"
	r.Get(item+"/labels", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		ids, err := s.ItemLabels(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"label_ids": ids})
		return nil
	}))
	r.Put(item+"/labels", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			LabelIDs []uuid.UUID `json:"label_ids"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		ids, err := s.SetItemLabels(r.Context(), actor(r), ref(r), seq, in.LabelIDs)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"label_ids": ids})
		return nil
	}))
	r.Patch(item+"/labels", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			AddLabelIDs    []uuid.UUID `json:"add_label_ids"`
			RemoveLabelIDs []uuid.UUID `json:"remove_label_ids"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		ids, err := s.DeltaItemLabels(r.Context(), actor(r), ref(r), seq, in.AddLabelIDs, in.RemoveLabelIDs)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"label_ids": ids})
		return nil
	}))

	r.Post(item+"/archive", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		if err := s.ArchiveItem(r.Context(), actor(r), ref(r), seq); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete(item+"/archive", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		if err := s.RestoreArchived(r.Context(), actor(r), ref(r), seq); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete(item, httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		if err := s.DeleteItem(r.Context(), actor(r), ref(r), seq); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/projects/{ref}/archive/work-items", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.ListArchived(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	r.Get("/projects/{ref}/trash/work-items", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.ListTrash(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	r.Post("/projects/{ref}/trash/work-items/{id}/restore", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		tid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.RestoreTrashed(r.Context(), actor(r), ref(r), tid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete("/projects/{ref}/trash/work-items/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		tid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.PurgeTrashed(r.Context(), actor(r), ref(r), tid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get(item+"/reactions", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		v, err := s.ItemReactions(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	react := func(on, comment bool) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			seq, err := seqParam(r)
			if err != nil {
				return err
			}
			var cid *uuid.UUID
			if comment {
				c, err := id(r)
				if err != nil {
					return err
				}
				cid = &c
			}
			if err := s.React(r.Context(), actor(r), ref(r), seq, cid, chi.URLParam(r, "emoji"), on); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
	}
	r.Put(item+"/reactions/{emoji}", react(true, false))
	r.Delete(item+"/reactions/{emoji}", react(false, false))
	r.Put(item+"/comments/{id}/reactions/{emoji}", react(true, true))
	r.Delete(item+"/comments/{id}/reactions/{emoji}", react(false, true))
	r.Get("/projects/{ref}/templates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.ListTemplates(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	r.Post("/projects/{ref}/templates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in TemplateInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.CreateTemplate(r.Context(), actor(r), ref(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Post("/projects/{ref}/templates/starter", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.AddStarterTemplates(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Patch("/projects/{ref}/templates/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		tid, err := id(r)
		if err != nil {
			return err
		}
		var in TemplateInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.UpdateTemplate(r.Context(), actor(r), ref(r), tid, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/projects/{ref}/templates/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		tid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteTemplate(r.Context(), actor(r), ref(r), tid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/work-items", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		v, err := s.ListAcross(r.Context(), actor(r), AcrossFilters{StateGroup: q.Get("state_group"), Priority: q.Get("priority"), Assignee: q.Get("assignee"), Project: q.Get("project"), Q: q.Get("q")})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	r.Get("/projects/{ref}/estimate", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.GetEstimate(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Put("/projects/{ref}/estimate", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in EstimateInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.SetEstimate(r.Context(), actor(r), ref(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Get("/projects/{ref}/types", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.ListTypes(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	r.Post("/projects/{ref}/types", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in TypeInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.CreateType(r.Context(), actor(r), ref(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Patch("/projects/{ref}/types/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		tid, err := id(r)
		if err != nil {
			return err
		}
		var in TypeInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.UpdateType(r.Context(), actor(r), ref(r), tid, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/projects/{ref}/types/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		tid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteType(r.Context(), actor(r), ref(r), tid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/projects/{ref}/workflow", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.GetWorkflow(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Put("/projects/{ref}/workflow", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Workflow
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.SetWorkflow(r.Context(), actor(r), ref(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Get(item+"/worklogs", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		v, err := s.ListWorklogs(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Post(item+"/worklogs", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in WorklogInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.AddWorklog(r.Context(), actor(r), ref(r), seq, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Delete(item+"/worklogs/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		lid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteWorklog(r.Context(), actor(r), ref(r), seq, lid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/projects/{ref}/time", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		v, err := s.TimeSummary(r.Context(), actor(r), ref(r), q.Get("from"), q.Get("to"))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Get("/projects/{ref}/attention", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.Attention(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Get("/projects/{ref}/overview", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.Overview(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Get(item+"/subscription", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		v, err := s.Subscription(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	setSub := func(on bool) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			seq, err := seqParam(r)
			if err != nil {
				return err
			}
			v, err := s.SetSubscription(r.Context(), actor(r), ref(r), seq, on)
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, v)
			return nil
		})
	}
	r.Put(item+"/subscription", setSub(true))
	r.Delete(item+"/subscription", setSub(false))
	r.Get(item+"/links", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		l, err := s.ListLinks(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post(item+"/links", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct{ Title, URL string }
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		l, err := s.AddLink(r.Context(), actor(r), ref(r), seq, in.Title, in.URL)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, l)
		return nil
	}))
	r.Delete(item+"/links/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		lid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteLink(r.Context(), actor(r), ref(r), seq, lid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get(item+"/activity", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		v, err := s.ListActivity(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	r.Get(item+"/comments", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		c, err := s.ListComments(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": c})
		return nil
	}))
	r.Post(item+"/comments", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct{ Body string }
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		c, err := s.AddComment(r.Context(), actor(r), ref(r), seq, in.Body)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, c)
		return nil
	}))
	r.Patch(item+"/comments/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		cid, err := id(r)
		if err != nil {
			return err
		}
		var in struct{ Body string }
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		c, err := s.EditComment(r.Context(), actor(r), ref(r), seq, cid, in.Body)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, c)
		return nil
	}))
	s.mountAttachments(r, item)
	r.Delete(item+"/comments/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		cid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteComment(r.Context(), actor(r), ref(r), seq, cid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	r.Get(item+"/relations", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		rel, err := s.ListRelations(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": rel})
		return nil
	}))
	r.Post(item+"/relations", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			Target string `json:"target"`
			Type   string `json:"type"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.AddRelation(r.Context(), actor(r), ref(r), seq, in.Target, in.Type); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete(item+"/relations", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		if err := s.RemoveRelation(r.Context(), actor(r), ref(r), seq, r.URL.Query().Get("target")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

// mountAttachments registers the routes of the files attached to a work item.
func (s *Service) mountAttachments(r chi.Router, item string) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get(item+"/attachments", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		list, err := s.ListAttachments(r.Context(), actor(r), ref(r), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
		return nil
	}))
	r.Post(item+"/attachments", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			Filename    string `json:"filename"`
			ContentType string `json:"content_type"`
			Size        int64  `json:"size"`
			Embed       bool   `json:"embed"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		g, err := s.RequestUpload(r.Context(), actor(r), ref(r), seq, in.Filename, in.ContentType, in.Size, in.Embed)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, g)
		return nil
	}))
	r.Post(item+"/attachments/{id}/complete", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		aid, err := id(r)
		if err != nil {
			return err
		}
		att, err := s.CompleteUpload(r.Context(), actor(r), ref(r), seq, aid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, att)
		return nil
	}))
	r.Get(item+"/attachments/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		aid, err := id(r)
		if err != nil {
			return err
		}
		l, err := s.DownloadLink(r.Context(), actor(r), ref(r), seq, aid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, l)
		return nil
	}))
	r.Get(item+"/attachments/{id}/content", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		aid, err := id(r)
		if err != nil {
			return err
		}
		address, contentType, size, err := s.attachmentContent(r.Context(), actor(r), ref(r), seq, aid)
		if err != nil {
			return err
		}
		if httpx.IsInlineMedia(contentType) {
			return httpx.ServeInlineMedia(w, r, address, contentType, size)
		}
		// The address is the storage's own signed link rather than a caller's, but it is still
		// checked: a redirect only ever points at http(s), and a stored address that is not one
		// is a server fault, not a download.
		u, err := url.Parse(address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("stored address %q is not an http(s) URL", address)
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Location", u.String())
		w.WriteHeader(http.StatusFound)
		return nil
	}))
	r.Delete(item+"/attachments/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		aid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteAttachment(r.Context(), actor(r), ref(r), seq, aid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
