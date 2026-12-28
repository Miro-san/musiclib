package lookup

import "context"

// AlbumProvider is the read-only lookup interface implemented by AppleClient,
// MusicBrainzClient and ChainedClient.
type AlbumProvider interface {
	LookupAlbum(ctx context.Context, q Query) (Result, error)
}

// ChainedClient queries primary (Apple iTunes) first and calls fallback
// (MusicBrainz) ONLY when primary returns StatusNotFound. Network or offline
// errors from either provider fail closed immediately (DECISIONS #20).
type ChainedClient struct {
	primary  AlbumProvider
	fallback AlbumProvider
}

// NewChainedClient constructs the production Apple -> MusicBrainz fallback
// chain sharing the same standalone lookup cache directory.
func NewChainedClient(opts Options) (*ChainedClient, error) {
	apple, err := NewAppleClient(opts)
	if err != nil {
		return nil, err
	}
	mbOpts := Options{
		CacheDir:   opts.CacheDir,
		CacheTTL:   opts.CacheTTL,
		HTTPClient: opts.HTTPClient,
		RetryBase:  opts.RetryBase,
		MaxRetries: opts.MaxRetries,
		Now:        opts.Now,
	}
	if opts.MinInterval < 0 {
		mbOpts.MinInterval = -1
	}
	mb, err := NewMusicBrainzClient(mbOpts)
	if err != nil {
		return nil, err
	}
	return &ChainedClient{primary: apple, fallback: mb}, nil
}

// NewChainedClientWithProviders wires custom providers (e.g. for unit tests).
func NewChainedClientWithProviders(primary, fallback AlbumProvider) *ChainedClient {
	return &ChainedClient{primary: primary, fallback: fallback}
}

// LookupAlbum queries primary first; falls back ONLY on StatusNotFound.
func (c *ChainedClient) LookupAlbum(ctx context.Context, q Query) (Result, error) {
	res, err := c.primary.LookupAlbum(ctx, q)
	if err != nil {
		return Result{}, err
	}
	if res.Status != StatusNotFound || c.fallback == nil {
		return res, nil
	}
	return c.fallback.LookupAlbum(ctx, q)
}
