package cacheimport

import (
	"testing"
	"time"

	"github.com/containerd/containerd/v2/core/content"
	cacheimporttypes "github.com/moby/buildkit/cache/remotecache/v1/types"
	"github.com/moby/buildkit/session"
	"github.com/moby/buildkit/solver"
	ocispecs "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
)

func TestIsLazyRemote(t *testing.T) {
	descs := []ocispecs.Descriptor{
		{Digest: dgst("d0"), MediaType: ocispecs.MediaTypeImageLayerGzip},
		{Digest: dgst("d1"), MediaType: ocispecs.MediaTypeImageLayerGzip},
	}
	cfg := cacheimporttypes.CacheConfig{
		Layers: []cacheimporttypes.CacheLayer{
			{Blob: descs[0].Digest, ParentIndex: -1},
			{Blob: descs[1].Digest, ParentIndex: 0},
		},
		Records: []cacheimporttypes.CacheRecord{{
			Digest:  outputKey(dgst("foo"), 0),
			Results: []cacheimporttypes.CacheResult{{LayerIndex: 1, CreatedAt: time.Now()}},
		}},
	}
	res := solver.CacheResult{ID: remoteID(&solver.Remote{Descriptors: descs})}

	for _, tc := range []struct {
		name     string
		provider content.Provider
		lazy     bool
	}{
		{name: "pulled when read", provider: &testProvider{}, lazy: true},
		{name: "pulled when loaded", provider: &unlazyTestProvider{g: session.NewGroup("session")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := DescriptorProvider{}
			for _, desc := range descs {
				provider[desc.Digest] = DescriptorProviderPair{Descriptor: desc, Provider: tc.provider}
			}
			cc := NewCacheChains()
			require.NoError(t, ParseConfig(cfg, provider, cc))
			_, results, err := NewCacheKeyStorage(cc, nil)
			require.NoError(t, err)

			lr, ok := results.(interface {
				IsLazyRemote(solver.CacheResult) bool
			})
			require.True(t, ok)
			require.Equal(t, tc.lazy, lr.IsLazyRemote(res))
			require.False(t, lr.IsLazyRemote(solver.CacheResult{ID: "unknown"}))
		})
	}
}

type testProvider struct {
	content.Provider
}

type unlazyTestProvider struct {
	content.Provider
	g session.Group
}

func (p *unlazyTestProvider) UnlazySession(ocispecs.Descriptor) session.Group {
	return p.g
}
