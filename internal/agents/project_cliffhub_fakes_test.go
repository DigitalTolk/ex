package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/DigitalTolk/ex/internal/cliffhub"
	"github.com/DigitalTolk/ex/internal/model"
	"github.com/DigitalTolk/ex/internal/service"
	"github.com/DigitalTolk/ex/internal/store"
)

// Fakes for the CliffHub project source. Every name carries the chp prefix
// so these never collide with the other project fakes in this package.

var (
	chpNow     = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	errChpBoom = errors.New("chp boom")
)

func chpSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// chpClone deep-copies through JSON so the fake's catalogue and the
// systems the code under test caches never share memory.
func chpClone[T any](v T) T {
	var out T
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &out)
	return out
}

// ---------------------------------------------------------------- client

type chpWrite struct {
	op, actor, id string
	in            cliffhub.SystemInput
	screen        cliffhub.ScreenInput
	image         []byte
}

// chpClient is an in-memory CliffHub speaking the systemsClient contract:
// the list carries an ETag derived from its content, write responses carry
// no screens and name the agent people as employees (as CliffHub does).
type chpClient struct {
	off       bool
	systems   []cliffhub.System
	images    map[string][]byte // by screen id
	n         int
	listCalls []string // the ETag each list call sent
	writes    []chpWrite
	fail      func(op, actor string) error
	onList    func(n int)
}

func newChpClient() *chpClient { return &chpClient{images: map[string][]byte{}} }

func (c *chpClient) Configured() bool { return !c.off }

func (c *chpClient) err(op, actor string) error {
	if c.fail != nil {
		return c.fail(op, actor)
	}
	return nil
}

func (c *chpClient) tag() string {
	b, _ := json.Marshal(c.systems)
	return `"` + chpSHA(b)[:12] + `"`
}

func (c *chpClient) ListSystems(_ context.Context, etag string) ([]cliffhub.System, string, bool, error) {
	c.listCalls = append(c.listCalls, etag)
	if c.onList != nil {
		c.onList(len(c.listCalls))
	}
	if err := c.err("list", ""); err != nil {
		return nil, "", false, err
	}
	if etag != "" && etag == c.tag() {
		return nil, etag, true, nil
	}
	return chpClone(c.systems), c.tag(), false, nil
}

func (c *chpClient) find(id string) *cliffhub.System {
	for i := range c.systems {
		if c.systems[i].ID == id {
			return &c.systems[i]
		}
	}
	return nil
}

func chpApplyInput(sys *cliffhub.System, in cliffhub.SystemInput) {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&sys.Name, in.Name)
	set(&sys.Description, in.Description)
	set(&sys.ProjectType, in.ProjectType)
	set(&sys.Instructions, in.Instructions)
	set(&sys.DesignNotes, in.DesignNotes)
	set(&sys.UILibrary, in.UILibrary)
	set(&sys.ThemeCSS, in.ThemeCSS)
	set(&sys.ThemeFilename, in.ThemeFilename)
	if in.URLs != nil {
		sys.URLs = *in.URLs
	}
	if in.RepoLinks != nil {
		sys.RepoLinks = *in.RepoLinks
	}
	if in.DesignLinks != nil {
		sys.DesignLinks = *in.DesignLinks
	}
}

// response is a system as a write response shows it.
func chpResponse(sys cliffhub.System) *cliffhub.System {
	out := chpClone(sys)
	out.Screens = nil
	out.AgentEmployees = nil
	for _, e := range out.AgentEmails {
		out.AgentEmployees = append(out.AgentEmployees, cliffhub.AgentEmployee{Email: e})
	}
	out.AgentEmails = nil
	return &out
}

func (c *chpClient) CreateSystem(_ context.Context, actor string, in cliffhub.SystemInput) (*cliffhub.System, error) {
	c.writes = append(c.writes, chpWrite{op: "create", actor: actor, in: chpClone(in)})
	if err := c.err("create", actor); err != nil {
		return nil, err
	}
	c.n++
	sys := cliffhub.System{ID: fmt.Sprintf("sys-new-%d", c.n), IsActive: true, AgentEmails: []string{actor}}
	chpApplyInput(&sys, in)
	c.systems = append(c.systems, sys)
	return chpResponse(sys), nil
}

func (c *chpClient) UpdateSystem(_ context.Context, actor, id string, in cliffhub.SystemInput) (*cliffhub.System, error) {
	c.writes = append(c.writes, chpWrite{op: "update", actor: actor, id: id, in: chpClone(in)})
	if err := c.err("update", actor); err != nil {
		return nil, err
	}
	sys := c.find(id)
	if sys == nil {
		return nil, &cliffhub.Error{Status: 404, Message: "no such system"}
	}
	chpApplyInput(sys, in)
	return chpResponse(*sys), nil
}

func (c *chpClient) ScreenImage(_ context.Context, _, screenID string) ([]byte, error) {
	if err := c.err("image", ""); err != nil {
		return nil, err
	}
	return c.images[screenID], nil
}

func (c *chpClient) CreateScreen(_ context.Context, actor, systemID string, in cliffhub.ScreenInput, image []byte) (*cliffhub.Screen, error) {
	c.writes = append(c.writes, chpWrite{op: "createScreen", actor: actor, id: systemID, screen: in, image: image})
	if err := c.err("createScreen", actor); err != nil {
		return nil, err
	}
	c.n++
	rs := cliffhub.Screen{ID: fmt.Sprintf("scr-new-%d", c.n), Page: in.Page, Description: in.Description,
		Viewport: in.Viewport, State: in.State, SeenBy: in.SeenBy, Route: in.Route, ImageSHA256: chpSHA(image)}
	c.images[rs.ID] = image
	if sys := c.find(systemID); sys != nil {
		sys.Screens = append(sys.Screens, rs)
	}
	return &rs, nil
}

func (c *chpClient) UpdateScreen(_ context.Context, actor, systemID, screenID string, in cliffhub.ScreenInput, image []byte) (*cliffhub.Screen, error) {
	c.writes = append(c.writes, chpWrite{op: "updateScreen", actor: actor, id: systemID + "/" + screenID, screen: in, image: image})
	if err := c.err("updateScreen", actor); err != nil {
		return nil, err
	}
	sha := "unchanged-sha"
	if image != nil {
		sha = chpSHA(image)
	}
	return &cliffhub.Screen{ID: screenID, Page: in.Page, ImageSHA256: sha}, nil
}

func (c *chpClient) DeleteScreen(_ context.Context, actor, systemID, screenID string) error {
	c.writes = append(c.writes, chpWrite{op: "deleteScreen", actor: actor, id: systemID + "/" + screenID})
	if err := c.err("deleteScreen", actor); err != nil {
		return err
	}
	if sys := c.find(systemID); sys != nil {
		sys.Screens = slices.DeleteFunc(sys.Screens, func(rs cliffhub.Screen) bool { return rs.ID == screenID })
	}
	return nil
}

func (c *chpClient) writesOf(op string) []chpWrite {
	var out []chpWrite
	for _, w := range c.writes {
		if w.op == op {
			out = append(out, w)
		}
	}
	return out
}

// ---------------------------------------------------------------- store

type chpStore struct {
	projects map[string]*model.CodingProject
	screens  map[string]map[string]*model.ProjectScreen
	themes   map[string]*model.ProjectTheme
	fail     func(op, id string) error
}

func newChpStore() *chpStore {
	return &chpStore{
		projects: map[string]*model.CodingProject{},
		screens:  map[string]map[string]*model.ProjectScreen{},
		themes:   map[string]*model.ProjectTheme{},
	}
}

func (m *chpStore) err(op, id string) error {
	if m.fail != nil {
		return m.fail(op, id)
	}
	return nil
}

func (m *chpStore) CreateProject(_ context.Context, p *model.CodingProject) error {
	if err := m.err("create", p.Key); err != nil {
		return err
	}
	if m.projects[p.Key] != nil {
		return store.ErrAlreadyExists
	}
	cp := *p
	m.projects[p.Key] = &cp
	return nil
}

func (m *chpStore) UpdateProject(_ context.Context, p *model.CodingProject) error {
	if err := m.err("update", p.Key); err != nil {
		return err
	}
	cp := *p
	m.projects[p.Key] = &cp
	return nil
}

func (m *chpStore) ListProjects(context.Context) ([]*model.CodingProject, error) {
	if err := m.err("list", ""); err != nil {
		return nil, err
	}
	out := []*model.CodingProject{}
	for _, p := range m.projects {
		cp := *p
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (m *chpStore) PutScreen(_ context.Context, sc *model.ProjectScreen) error {
	if err := m.err("putScreen", sc.ID); err != nil {
		return err
	}
	if m.screens[sc.ProjectKey] == nil {
		m.screens[sc.ProjectKey] = map[string]*model.ProjectScreen{}
	}
	cp := *sc
	m.screens[sc.ProjectKey][sc.ID] = &cp
	return nil
}

func (m *chpStore) ListScreens(_ context.Context, key string) ([]*model.ProjectScreen, error) {
	if err := m.err("listScreens", key); err != nil {
		return nil, err
	}
	out := []*model.ProjectScreen{}
	for _, sc := range m.screens[key] {
		cp := *sc
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *chpStore) DeleteScreen(_ context.Context, key, id string) error {
	if err := m.err("deleteScreen", id); err != nil {
		return err
	}
	delete(m.screens[key], id)
	return nil
}

func (m *chpStore) PutProjectTheme(_ context.Context, t *model.ProjectTheme) error {
	if err := m.err("putTheme", t.ProjectKey); err != nil {
		return err
	}
	cp := *t
	m.themes[t.ProjectKey] = &cp
	return nil
}

func (m *chpStore) GetProjectTheme(_ context.Context, key string) (*model.ProjectTheme, error) {
	if err := m.err("getTheme", key); err != nil {
		return nil, err
	}
	t := m.themes[key]
	if t == nil {
		return nil, store.ErrNotFound
	}
	cp := *t
	return &cp, nil
}

func (m *chpStore) DeleteProjectTheme(_ context.Context, key string) error {
	if err := m.err("deleteTheme", key); err != nil {
		return err
	}
	delete(m.themes, key)
	return nil
}

// ---------------------------------------------------------------- users

type chpUsers map[string]*model.User

func (u chpUsers) GetUser(_ context.Context, id string) (*model.User, error) {
	if x := u[id]; x != nil {
		cp := *x
		return &cp, nil
	}
	return nil, store.ErrNotFound
}

// ---------------------------------------------------------------- images

type chpErrReader struct{}

func (chpErrReader) Read([]byte) (int, error) { return 0, errChpBoom }

type chpImages struct {
	data     map[string][]byte          // attachment id -> bytes
	refs     map[string]map[string]bool // attachment id -> refs
	imported []service.ImportImageParams
	n        int
	fail     func(op, id string) error
}

func newChpImages() *chpImages {
	return &chpImages{data: map[string][]byte{}, refs: map[string]map[string]bool{}}
}

func (m *chpImages) err(op, id string) error {
	if m.fail != nil {
		return m.fail(op, id)
	}
	return nil
}

func (m *chpImages) ImportImage(_ context.Context, p service.ImportImageParams) (*model.Attachment, error) {
	if err := m.err("import", p.Name); err != nil {
		return nil, err
	}
	m.imported = append(m.imported, p)
	m.n++
	id := fmt.Sprintf("att-imp-%d", m.n)
	m.data[id] = p.Data
	return &model.Attachment{ID: id}, nil
}

func (m *chpImages) OpenByID(_ context.Context, id string) (io.ReadCloser, *model.Attachment, error) {
	if err := m.err("open", id); err != nil {
		return nil, nil, err
	}
	if err := m.err("read", id); err != nil {
		return io.NopCloser(chpErrReader{}), &model.Attachment{ID: id}, nil
	}
	return io.NopCloser(bytes.NewReader(m.data[id])), &model.Attachment{ID: id}, nil
}

func (m *chpImages) AddRef(_ context.Context, id, ref string) error {
	if err := m.err("addRef", id); err != nil {
		return err
	}
	if m.refs[id] == nil {
		m.refs[id] = map[string]bool{}
	}
	m.refs[id][ref] = true
	return nil
}

func (m *chpImages) RemoveRef(_ context.Context, id, ref string) error {
	delete(m.refs[id], ref)
	return m.err("removeRef", id)
}

func (m *chpImages) has(id, ref string) bool { return m.refs[id][ref] }

// ---------------------------------------------------------------- fixture

type chpFixture struct {
	c       *chpClient
	st      *chpStore
	users   chpUsers
	img     *chpImages
	s       *CliffHubProjects
	changes int
}

func newChpFixture(t *testing.T) *chpFixture {
	t.Helper()
	f := &chpFixture{
		c:  newChpClient(),
		st: newChpStore(),
		users: chpUsers{
			"u-alice":   {ID: "u-alice", DisplayName: "Alice", Email: " Alice@Example.com "},
			"u-bob":     {ID: "u-bob", DisplayName: "Bob", Email: "bob@example.com"},
			"u-noemail": {ID: "u-noemail", DisplayName: "Nomail"},
		},
		img: newChpImages(),
	}
	f.s = NewCliffHubProjects(f.c, f.st, f.users, f.img, " git.example.com ", "https://hub.example.com/")
	f.s.now = func() time.Time { return chpNow }
	f.s.SetOnChange(func(context.Context) { f.changes++ })
	return f
}

func (f *chpFixture) sync(t *testing.T, force bool) *ProjectSyncResult {
	t.Helper()
	res, err := f.s.Sync(context.Background(), force)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	return res
}

func (f *chpFixture) project(t *testing.T, key string) *model.CodingProject {
	t.Helper()
	p := f.st.projects[key]
	if p == nil {
		t.Fatalf("no project %q in the store (have %v)", key, chpKeys(f.st.projects))
	}
	return p
}

func chpKeys[V any](m map[string]V) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// chpFailOn fails exactly the named op (any id when id is "").
func chpFailOn(op, id string, err error) func(string, string) error {
	return func(o, i string) error {
		if o == op && (id == "" || i == id) {
			return err
		}
		return nil
	}
}
