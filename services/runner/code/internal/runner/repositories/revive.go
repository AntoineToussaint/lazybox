package repositories

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

// Reviver clones a repository whose copy was deleted again, as the importer
// clones one (collections.Manager.ReviveRepository moves it into place): a
// bare clone with the account's token for a GitHub source (withCredential
// hands it over only for the clone; it never reaches argv, the origin URL or
// Git config), the fetch refspec a pushed branch needs, and, at a path this
// importer owns, its ownership record, so the copy is refreshed as before.
func (i *Importer) Reviver(withCredential func(context.Context, func(string) error) error) collections.SourceCloner {
	return func(ctx context.Context, r collections.Repository, destination string) error {
		clone := func(token string) error { return i.git.Clone(ctx, r.SourceURL, destination, token) }
		var err error
		if gitidentity.GitHubName(r.SourceURL) != "" && withCredential != nil {
			err = withCredential(ctx, clone)
		} else {
			err = clone("")
		}
		if err != nil {
			return err
		}
		if _, err = EnsureOriginFetch(ctx, destination); err != nil {
			return err
		}
		if r.ID == "" || !samePath(r.Path, filepath.Join(i.root, r.ID, "source.git")) {
			return nil
		}
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		marker, err := os.OpenFile(filepath.Join(destination, "lazybox-source.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = marker.Write(data)
		if err == nil {
			err = marker.Sync()
		}
		if closeErr := marker.Close(); err == nil {
			err = closeErr
		}
		return err
	}
}
