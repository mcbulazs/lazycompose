package ui

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mcbulazs/lazycompose/internal/compose"
	"github.com/mcbulazs/lazycompose/internal/registry"
	"github.com/mcbulazs/lazycompose/internal/remote"
)

// Services whose image tag points to a newer image in the registry than the
// one their container runs get a marker: ↑ while the newer image still has
// to be pulled, ↻ once it is pulled and the container only has to be
// recreated. The registry is asked at most once per UpdateEvery for each
// image; after an action only the local side is checked again, so a pull
// or an up changes the marker straight away.

const (
	updateMark   = "↑"
	recreateMark = "↻"
)

// updateKind is what a service needs to run the registry's image.
type updateKind int

const (
	noUpdate     updateKind = iota
	needRecreate            // pulled, the container still runs the old image
	needPull
)

func (k updateKind) mark() string {
	switch k {
	case needPull:
		return updateMark
	case needRecreate:
		return recreateMark
	}
	return ""
}

// firstCheckAfter lets the app start before the first check.
const firstCheckAfter = 5 * time.Second

// registryWorkers is how many registry requests run at once.
const registryWorkers = 4

type remoteDigest struct {
	digest string // "" when the registry could not be asked
	at     time.Time
}

type updateState struct {
	remote   map[string]remoteDigest          // by image ref
	avail    map[string]map[string]updateKind // env dir -> services with an update
	checking bool
	again    bool // a check was asked for while one was running
}

type updateTickMsg struct{}

type updatesCheckedMsg struct {
	images []compose.ServiceImage
	remote map[string]remoteDigest // refs asked this time
	err    error
}

// envUpdate is the most an environment's services need: a pull before a
// recreate.
func (m Model) envUpdate(dir string) updateKind {
	k := noUpdate
	for _, s := range m.upd.avail[dir] {
		k = max(k, s)
	}
	return k
}

func (m Model) firstUpdateCheck() tea.Cmd {
	if m.opts.UpdateEvery <= 0 {
		return nil
	}
	return tea.Tick(firstCheckAfter, func(time.Time) tea.Msg { return updateTickMsg{} })
}

// recheckUpdates runs a check after an action changed containers or images.
func (m *Model) recheckUpdates() tea.Cmd {
	if m.opts.UpdateEvery <= 0 {
		return nil
	}
	if m.upd.checking {
		m.upd.again = true
		return nil
	}
	return m.startUpdateCheck()
}

func (m *Model) startUpdateCheck() tea.Cmd {
	m.upd.checking = true
	cache := make(map[string]remoteDigest, len(m.upd.remote))
	for k, v := range m.upd.remote {
		cache[k] = v
	}
	return checkUpdates(registry.New(), m.hosts, cache, m.opts.UpdateEvery)
}

func (m Model) handleUpdates(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case updateTickMsg:
		next := tea.Tick(m.opts.UpdateEvery, func(time.Time) tea.Msg { return updateTickMsg{} })
		if m.upd.checking {
			return m, next
		}
		return m, tea.Batch(next, m.startUpdateCheck())

	case updatesCheckedMsg:
		m.upd.checking = false
		if msg.err == nil {
			if m.upd.remote == nil {
				m.upd.remote = map[string]remoteDigest{}
			}
			for k, v := range msg.remote {
				m.upd.remote[k] = v
			}
			m.upd.avail = findUpdates(msg.images, m.upd.remote)
			m.refreshTable()
		}
		if m.upd.again {
			m.upd.again = false
			return m, m.startUpdateCheck()
		}
	}
	return m, nil
}

// outdated reports whether img's container does not run the image the
// registry has. Images without registry digests were built locally and are
// skipped.
func outdated(img compose.ServiceImage, remote map[string]remoteDigest) bool {
	r := remote[img.Ref]
	return r.digest != "" && len(img.Digests) > 0 && !slices.Contains(img.Digests, r.digest)
}

// findUpdates lists services whose image is not the one the registry has,
// and whether that image is pulled already.
func findUpdates(images []compose.ServiceImage, remote map[string]remoteDigest) map[string]map[string]updateKind {
	out := map[string]map[string]updateKind{}
	for _, img := range images {
		if !outdated(img, remote) {
			continue
		}
		if out[img.Dir] == nil {
			out[img.Dir] = map[string]updateKind{}
		}
		k := needPull
		if slices.Contains(img.TagDigests, remote[img.Ref].digest) {
			k = needRecreate
		}
		out[img.Dir][img.Service] = k
	}
	return out
}

type digester interface {
	Digest(ctx context.Context, ref registry.Ref) (string, error)
}

// checkUpdates reads the images on the hosts and asks the registry about
// the refs that are not in cache or are older than every. A host that
// cannot be read is left out; it fails only when none can. For the images
// with an update it reads what their tag points to on the host, to tell a
// pulled update from one still to pull.
func checkUpdates(reg digester, hosts []*remote.Host, cache map[string]remoteDigest, every time.Duration) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var images []compose.ServiceImage
		var from []*remote.Host // the host of each image
		var firstErr error
		read := 0
		for _, h := range hosts {
			imgs, err := compose.ServiceImages(ctx, h)
			if err != nil {
				firstErr = cmp.Or(firstErr, err)
				continue
			}
			read++
			images = append(images, imgs...)
			for range imgs {
				from = append(from, h)
			}
		}
		if read == 0 && firstErr != nil {
			return updatesCheckedMsg{err: firstErr}
		}
		asked := askRegistries(ctx, reg, images, cache, every)
		known := make(map[string]remoteDigest, len(cache)+len(asked))
		for k, v := range cache {
			known[k] = v
		}
		for k, v := range asked {
			known[k] = v
		}
		readTags(images, from, known, func(h *remote.Host, ref string) []string {
			return compose.TagDigests(ctx, h, ref)
		})
		return updatesCheckedMsg{images: images, remote: asked}
	}
}

type tagKey struct {
	h   *remote.Host
	ref string
}

// readTags fills in TagDigests for the outdated images, reading each ref
// once per host.
func readTags(images []compose.ServiceImage, from []*remote.Host, known map[string]remoteDigest, read func(*remote.Host, string) []string) {
	done := map[tagKey][]string{}
	for i := range images {
		if !outdated(images[i], known) {
			continue
		}
		k := tagKey{from[i], images[i].Ref}
		d, ok := done[k]
		if !ok {
			d = read(k.h, k.ref)
			done[k] = d
		}
		images[i].TagDigests = d
	}
}

func askRegistries(ctx context.Context, reg digester, images []compose.ServiceImage, cache map[string]remoteDigest, every time.Duration) map[string]remoteDigest {
	now := time.Now()
	var refs []string
	seen := map[string]bool{}
	for _, img := range images {
		if seen[img.Ref] || len(img.Digests) == 0 {
			continue
		}
		seen[img.Ref] = true
		if c, ok := cache[img.Ref]; ok && now.Sub(c.at) < every {
			continue
		}
		refs = append(refs, img.Ref)
	}

	out := map[string]remoteDigest{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, registryWorkers)
	for _, ref := range refs {
		r, ok := registry.ParseRef(ref)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			d, err := reg.Digest(ctx, r)
			if err != nil {
				d = "" // private or unreachable: remembered, so it is not retried until next time
			}
			mu.Lock()
			out[ref] = remoteDigest{digest: d, at: now}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
