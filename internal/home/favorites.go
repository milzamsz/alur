package home

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/home/homedb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

const maxFavorites = 100

// Favorite is one starred thing.
type Favorite struct {
	Kind      string    `json:"kind"`
	ID        uuid.UUID `json:"id"`
	Project   string    `json:"project"`
	Label     string    `json:"label"`
	Title     string    `json:"title"`
	Sequence  int32     `json:"sequence"`
	StarredAt time.Time `json:"starred_at"`
	// FolderID is the folder the person put it in; null at the top level.
	FolderID *uuid.UUID `json:"folder_id"`
	Position int32      `json:"position"`
}

// Folder is a named group of favorites, private to the person.
type Folder struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Position int32     `json:"position"`
}

func (s *Service) mountFavorites(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	target := func(r *http.Request) (string, uuid.UUID, error) {
		kind := chi.URLParam(r, "kind")
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil || !kinds[kind] {
			return "", uuid.Nil, httpx.NotFound()
		}
		return kind, id, nil
	}
	s.mountFavoriteLayout(r)
	r.Get("/favorites", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		ps, err := s.Projects.List(r.Context(), a, false)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(ps))
		for _, x := range ps {
			ids = append(ids, x.ID)
		}
		rows, err := homedb.New(s.Pool).ListFavorites(r.Context(), homedb.ListFavoritesParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Wiki: a.Role != tenant.RoleGuest, ProjectIds: ids})
		if err != nil {
			return err
		}
		items := make([]Favorite, 0, len(rows))
		for _, x := range rows {
			var folder *uuid.UUID
			if x.FolderID.Valid {
				folder = &x.FolderID.UUID
			}
			items = append(items, Favorite{x.Kind, x.ID, x.Project, x.Label, x.Title, x.Sequence, x.StarredAt, folder, x.Position})
		}
		fs, err := homedb.New(s.Pool).ListFavoriteFolders(r.Context(), homedb.ListFavoriteFoldersParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
		if err != nil {
			return err
		}
		folders := make([]Folder, 0, len(fs))
		for _, f := range fs {
			folders = append(folders, Folder{f.ID, f.Name, f.Position})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "folders": folders})
		return nil
	}))
	// Starring is idempotent. The thing must be in the workspace; whether the person may open it is decided when the list is read.
	r.Put("/favorites/{kind}/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		kind, id, err := target(r)
		if err != nil {
			return err
		}
		a := actor(r)
		q := homedb.New(s.Pool)
		found, err := q.EntityExists(r.Context(), homedb.EntityExistsParams{WorkspaceID: a.WorkspaceID, Column2: kind, ID: id})
		if err != nil {
			return err
		}
		if !found {
			return httpx.NotFound()
		}
		n, err := q.CountFavorites(r.Context(), homedb.CountFavoritesParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
		if err != nil {
			return err
		}
		if n >= maxFavorites {
			return httpx.Validation("too many favorites", map[string]string{"id": "at most 100 favorites"})
		}
		if _, err := q.AddFavorite(r.Context(), homedb.AddFavoriteParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Kind: kind, EntityID: id}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete("/favorites/{kind}/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		kind, id, err := target(r)
		if err != nil {
			return err
		}
		a := actor(r)
		if _, err := homedb.New(s.Pool).RemoveFavorite(r.Context(), homedb.RemoveFavoriteParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Kind: kind, EntityID: id}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent) // not being a favorite already is the state asked for
		return nil
	}))
}
