package home

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/home/homedb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

const (
	maxFolders      = 20
	maxFolderName   = 60
	maxOrderedItems = 500
)

func cleanFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxFolderName {
		return "", httpx.Validation("invalid folder", map[string]string{"name": "1 to 60 characters"})
	}
	return name, nil
}

// mountFavoriteLayout serves the person's own arrangement of the sidebar: folders for favorites, where each favorite
// sits, and the order of the project list.
func (s *Service) mountFavoriteLayout(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	folderID := func(r *http.Request) (uuid.UUID, error) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return uuid.Nil, httpx.NotFound()
		}
		return id, nil
	}

	r.Post("/favorites/folders", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name string `json:"name"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		name, err := cleanFolderName(in.Name)
		if err != nil {
			return err
		}
		a := actor(r)
		q := homedb.New(s.Pool)
		n, err := q.CountFavoriteFolders(r.Context(), homedb.CountFavoriteFoldersParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
		if err != nil {
			return err
		}
		if n >= maxFolders {
			return httpx.Conflict("too many folders: delete some", map[string]string{"name": "at most 20 folders"})
		}
		f, err := q.CreateFavoriteFolder(r.Context(), homedb.CreateFavoriteFolderParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Name: name})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, Folder{f.ID, f.Name, f.Position})
		return nil
	}))
	r.Patch("/favorites/folders/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := folderID(r)
		if err != nil {
			return err
		}
		var in struct {
			Name string `json:"name"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		name, err := cleanFolderName(in.Name)
		if err != nil {
			return err
		}
		a := actor(r)
		f, err := homedb.New(s.Pool).RenameFavoriteFolder(r.Context(), homedb.RenameFavoriteFolderParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, ID: id, Name: name})
		if err == pgx.ErrNoRows {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, Folder{f.ID, f.Name, f.Position})
		return nil
	}))
	// Deleting a folder keeps what was in it: those favorites move to the top level.
	r.Delete("/favorites/folders/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := folderID(r)
		if err != nil {
			return err
		}
		a := actor(r)
		n, err := homedb.New(s.Pool).DeleteFavoriteFolder(r.Context(), homedb.DeleteFavoriteFolderParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	// The whole arrangement in one go, so a drop never leaves it half changed: the folders in order, and every favorite
	// with the folder it sits in, in order. Favorites that are not named keep their place.
	r.Put("/favorites/order", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Folders []uuid.UUID `json:"folders"`
			Items   []struct {
				Kind     string     `json:"kind"`
				ID       uuid.UUID  `json:"id"`
				FolderID *uuid.UUID `json:"folder_id"`
			} `json:"items"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if len(in.Folders) > maxFolders || len(in.Items) > maxFavorites {
			return httpx.Validation("too long", map[string]string{"items": "too many"})
		}
		a := actor(r)
		own, err := homedb.New(s.Pool).ListFavoriteFolders(r.Context(), homedb.ListFavoriteFoldersParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
		if err != nil {
			return err
		}
		mine := map[uuid.UUID]bool{}
		for _, f := range own {
			mine[f.ID] = true
		}
		for _, id := range in.Folders {
			if !mine[id] {
				return httpx.Validation("unknown folder", map[string]string{"folders": "not your folder"})
			}
		}
		for _, it := range in.Items {
			if !kinds[it.Kind] || (it.FolderID != nil && !mine[*it.FolderID]) {
				return httpx.Validation("invalid item", map[string]string{"items": "unknown kind or folder"})
			}
		}
		tx, err := s.Pool.Begin(r.Context())
		if err != nil {
			return err
		}
		defer tx.Rollback(r.Context()) //nolint:errcheck // a no-op once committed
		q := homedb.New(s.Pool).WithTx(tx)
		for i, id := range in.Folders {
			if _, err := q.SetFolderPosition(r.Context(), homedb.SetFolderPositionParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, ID: id, Position: int32(i)}); err != nil {
				return err
			}
		}
		for i, it := range in.Items {
			p := homedb.PlaceFavoriteParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Kind: it.Kind, EntityID: it.ID, Position: int32(i)}
			if it.FolderID != nil {
				p.FolderID = uuid.NullUUID{UUID: *it.FolderID, Valid: true}
			}
			if _, err := q.PlaceFavorite(r.Context(), p); err != nil {
				return err
			}
		}
		if err := tx.Commit(r.Context()); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	// The project list in the person's own order. Projects not named (new ones) follow, in the default order.
	r.Get("/project-order", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		ids, err := homedb.New(s.Pool).ListProjectOrder(r.Context(), homedb.ListProjectOrderParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
		if err != nil {
			return err
		}
		if ids == nil {
			ids = []uuid.UUID{}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"ids": ids})
		return nil
	}))
	r.Put("/project-order", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			IDs []uuid.UUID `json:"ids"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if len(in.IDs) > maxOrderedItems {
			return httpx.Validation("too long", map[string]string{"ids": "at most 500"})
		}
		a := actor(r)
		tx, err := s.Pool.Begin(r.Context())
		if err != nil {
			return err
		}
		defer tx.Rollback(r.Context()) //nolint:errcheck // a no-op once committed
		q := homedb.New(s.Pool).WithTx(tx)
		if err := q.ClearProjectOrder(r.Context(), homedb.ClearProjectOrderParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID}); err != nil {
			return err
		}
		seen := map[uuid.UUID]bool{}
		pos := int32(0)
		for _, id := range in.IDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			if err := q.SetProjectPosition(r.Context(), homedb.SetProjectPositionParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, ID: id, Position: pos}); err != nil {
				return err
			}
			pos++
		}
		if err := tx.Commit(r.Context()); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
