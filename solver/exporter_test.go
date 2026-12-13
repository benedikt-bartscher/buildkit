package solver

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/buildkit/identity"
	"github.com/moby/buildkit/session"
	"github.com/moby/buildkit/util/compression"
	digest "github.com/opencontainers/go-digest"
	ocispecs "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
)

func TestCompareCacheRecord(t *testing.T) {
	now := time.Now()
	a := &CacheRecord{CreatedAt: now, Priority: 1}
	b := &CacheRecord{CreatedAt: now, Priority: 2}
	c := &CacheRecord{CreatedAt: now.Add(1 * time.Second), Priority: 1}
	d := &CacheRecord{CreatedAt: now.Add(-1 * time.Second), Priority: 1}

	records := []*CacheRecord{b, nil, d, a, c, nil}
	slices.SortFunc(records, compareCacheRecord)

	names := map[*CacheRecord]string{
		a:   "a",
		b:   "b",
		c:   "c",
		d:   "d",
		nil: "nil",
	}
	var got []string
	for _, r := range records {
		got = append(got, names[r])
	}
	want := []string{"c", "a", "b", "d", "nil", "nil"}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected order: got %v, want %v", got, want)
	}
}

func TestCacheExportLazyRemote(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lazy  bool
		force bool
		load  bool
	}{
		{name: "lazy", lazy: true},
		{name: "lazy with forced compression", lazy: true, force: true, load: true},
		{name: "not lazy", load: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()

			remote := &Remote{Descriptors: []ocispecs.Descriptor{{Digest: digest.FromString("imported")}}}
			results := &lazyRemoteResultStorage{
				CacheResultStorage: NewInMemoryResultStorage(),
				remote:             remote,
				lazy:               tc.lazy,
			}
			l := NewSolver(SolverOpt{
				ResolveOpFunc: testOpResolver,
				DefaultCache:  NewCacheManager(ctx, identity.NewID(), NewInMemoryCacheStorage(), results),
			})
			defer l.Close()

			j, err := l.NewJob("j0")
			require.NoError(t, err)
			defer j.Discard()

			res, err := j.Build(ctx, Edge{
				Vertex: vtxSum(1, vtxOpt{inputs: []Edge{{Vertex: vtxConst(2, vtxOpt{})}}}),
			})
			require.NoError(t, err)

			opt := testExporterOpts(true)
			opt.CompressionOpt = &compression.Config{Type: compression.Gzip, Force: tc.force}
			target := &resultsExporterTarget{}
			_, err = res.CacheKeys()[0].Exporter.ExportTo(ctx, target, opt)
			require.NoError(t, err)

			var exported []*Remote
			for _, r := range target.results {
				exported = append(exported, r.Result)
			}
			require.Contains(t, exported, remote)
			if tc.load {
				require.EqualValues(t, 1, results.loads.Load())
				require.Len(t, exported, 2)
			} else {
				require.Zero(t, results.loads.Load())
				require.Len(t, exported, 1)
			}
		})
	}
}

type lazyRemoteResultStorage struct {
	CacheResultStorage
	remote *Remote
	lazy   bool
	loads  atomic.Int32
}

func (s *lazyRemoteResultStorage) Load(ctx context.Context, res CacheResult) (Result, error) {
	s.loads.Add(1)
	return s.CacheResultStorage.Load(ctx, res)
}

func (s *lazyRemoteResultStorage) LoadRemotes(context.Context, CacheResult, *compression.Config, session.Group) ([]*Remote, error) {
	return []*Remote{s.remote}, nil
}

func (s *lazyRemoteResultStorage) IsLazyRemote(CacheResult) bool {
	return s.lazy
}

type resultsExporterTarget struct {
	results []CacheExportResult
}

func (t *resultsExporterTarget) Add(_ digest.Digest, _ [][]CacheLink, results []CacheExportResult) (CacheExporterRecord, bool, error) {
	t.results = append(t.results, results...)
	return &testExporterRecord{}, true, nil
}
