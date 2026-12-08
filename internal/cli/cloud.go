package cli

import (
	"context"
	"os"

	"github.com/plongitudes/tesserae/internal/git"
)

// adoptRemote gives a cloud session's repository the remote it lacks. A
// session started with `claude --cloud` from a terminal is cloned from a
// bundle of the local checkout and has no remote, although its proxy
// reaches GitHub (tess-jr6, 2026-12-08; sync.md, Hooks); one started on
// claude.ai is a clone with origin. So in a cloud session, when the
// repository has no remote at all and remoteEnv names one, origin is added
// from it, and the URL is returned so the caller can say so. Any other
// case returns "": outside a cloud session a repository with no remote is
// a deliberate state, and a remote of any name means someone chose it.
func adoptRemote(ctx context.Context) (string, error) {
	if !restricted() {
		return "", nil
	}
	url := os.Getenv(remoteEnv)
	if url == "" {
		return "", nil
	}
	repo := git.Repo{}
	remotes, err := repo.Remotes(ctx)
	if err != nil {
		return "", err
	}
	if len(remotes) > 0 {
		return "", nil
	}
	if err := repo.AddRemote(ctx, "origin", url); err != nil {
		return "", err
	}
	return url, nil
}
