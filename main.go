package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/CirillaQL/JingHua/internal/ai"
	"github.com/CirillaQL/JingHua/internal/atomicfile"
	"github.com/CirillaQL/JingHua/internal/catalog"
	"github.com/CirillaQL/JingHua/internal/comfyui"
	"github.com/CirillaQL/JingHua/internal/edit"
	"github.com/CirillaQL/JingHua/internal/library"
	"github.com/CirillaQL/JingHua/internal/prompts"
	"github.com/CirillaQL/JingHua/internal/thumbnail"
	"github.com/CirillaQL/JingHua/locales"
	"github.com/egoist/mygo"
)

// Library manages the folders the user has granted the app access to.
// `mygo generate` turns its methods into typed TypeScript functions in
// src/mygo.ts.
type Library struct {
	store   *library.Store
	catalog *catalog.Catalog
}

// Folders returns the granted folders, each checked for reading now. It
// writes nothing to folders already found writable, so it is fit to call
// often.
func (l *Library) Folders() []library.Folder {
	return l.store.List()
}

// RecheckFolders returns the granted folders, each checked for reading and
// writing now, which creates and removes an empty file in each.
func (l *Library) RecheckFolders() []library.Folder {
	return l.store.Recheck()
}

// Browse lists the subfolders and images directly in the folder at path,
// which must be a granted folder or inside one.
func (l *Library) Browse(path string) (library.Listing, error) {
	listing, err := l.store.Browse(path)
	if err != nil {
		return listing, err
	}
	listing.Images = l.known(listing.Images)
	return listing, nil
}

// HasNested reports whether any subfolder of the folder at path has an
// image, at any depth.
func (l *Library) HasNested(ctx context.Context, path string) (bool, error) {
	return l.store.HasNested(ctx, path)
}

// BrowseNested returns the images in the subfolders of the folder at path,
// at any depth.
func (l *Library) BrowseNested(ctx context.Context, path string) (library.NestedImages, error) {
	nested, err := l.store.BrowseNested(ctx, path)
	if err != nil {
		return nested, err
	}
	nested.Images = l.known(nested.Images)
	return nested, nil
}

// known matches images with what is recorded, and returns them with one for
// all versions of an image. Those moved take their tags along. Without the
// catalog, all still show; the calls of Tags tell what is wrong.
func (l *Library) known(images []library.Image) []library.Image {
	err := l.catalog.Reconcile(images)
	if err == nil {
		images, err = l.catalog.Collapse(images)
	}
	if err != nil {
		log.Print(err)
	}
	return images
}

// Notice says, for the user, that the saved list of folders could not be
// read, or is empty. It goes away once a new list is saved.
func (l *Library) Notice() string {
	return l.store.Notice()
}

// pickFolders shows the system's dialog; the tests, which can't use it,
// replace it (e2e.go).
var pickFolders = func(ctx context.Context) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      mygo.CallerWindow(ctx),
		Title:       locales.DialogTitle(),
		Message:     locales.DialogMessage(),
		ButtonLabel: locales.DialogButton(),
		Directory:   true,
		Multiple:    true,
	})
}

// AddFolders asks the user to pick folders in the system's dialog, which
// grants the app access to them, and remembers them. Canceling the dialog
// changes nothing. It returns the granted folders.
func (l *Library) AddFolders(ctx context.Context) ([]library.Folder, error) {
	paths, err := pickFolders(ctx)
	if err != nil {
		return nil, err
	}
	if err := l.store.Add(paths...); err != nil {
		return nil, err
	}
	return l.store.List(), nil
}

// RemoveFolder forgets the folder at path; the folder itself is untouched.
// It returns the granted folders.
func (l *Library) RemoveFolder(path string) ([]library.Folder, error) {
	if err := l.store.Remove(path); err != nil {
		return nil, err
	}
	return l.store.List(), nil
}

// Tags manages the tags of images, kept apart from the images themselves.
type Tags struct {
	catalog *catalog.Catalog
}

// All returns every tag.
func (t *Tags) All() ([]catalog.Tag, error) {
	return t.catalog.Tags()
}

// Create makes a tag that no image has yet, in group, or in none for 0,
// with a color, as 0xRRGGBB, or a random one for -1.
func (t *Tags) Create(name string, group, color int64) error {
	return t.catalog.CreateTag(name, group, color)
}

// SetColor gives the tag name a color, as 0xRRGGBB.
func (t *Tags) SetColor(name string, color int64) error {
	return t.catalog.SetTagColor(name, color)
}

// SetGroup puts the tag name in group, or in none for 0.
func (t *Tags) SetGroup(name string, group int64) error {
	return t.catalog.SetTagGroup(name, group)
}

// Groups returns every group of tags.
func (t *Tags) Groups() ([]catalog.Group, error) {
	return t.catalog.Groups()
}

// CreateGroup makes a group without tags.
func (t *Tags) CreateGroup(name string) (catalog.Group, error) {
	return t.catalog.CreateGroup(name)
}

// RenameGroup gives the group id the name.
func (t *Tags) RenameGroup(id int64, name string) error {
	return t.catalog.RenameGroup(id, name)
}

// DeleteGroup deletes the group id. Its tags stay, in no group.
func (t *Tags) DeleteGroup(id int64) error {
	return t.catalog.DeleteGroup(id)
}

// Of returns the tags of the image at path.
func (t *Tags) Of(path string) ([]string, error) {
	return t.catalog.ImageTags(path)
}

// OfImages returns the tags of the images at paths, by path. Those without
// tags are left out.
func (t *Tags) OfImages(paths []string) (map[string][]string, error) {
	return t.catalog.TagsOfImages(paths)
}

// Add gives the image at path the tag name, and returns its tags.
func (t *Tags) Add(path, name string) ([]string, error) {
	return t.catalog.AddTag(path, name)
}

// AddToImages gives each of the images at paths the tags names.
func (t *Tags) AddToImages(paths, names []string) (catalog.Tagged, error) {
	return t.catalog.AddTags(paths, names)
}

// Remove takes the tag name off the image at path, and returns its tags.
func (t *Tags) Remove(path, name string) ([]string, error) {
	return t.catalog.RemoveTag(path, name)
}

// Rename gives the tag name the name to. Where another tag has that name, it
// merges the two if merge is set, and only says so otherwise.
func (t *Tags) Rename(name, to string, merge bool) (catalog.Renamed, error) {
	return t.catalog.RenameTag(name, to, merge)
}

// Delete takes the tag name off every image.
func (t *Tags) Delete(name string) error {
	return t.catalog.DeleteTag(name)
}

// Images returns the images that have the tag name.
func (t *Tags) Images(name string) (catalog.TagImages, error) {
	return t.catalog.TagImages(name)
}

// ExportXMP writes the tags of the images at paths to XMP files next to
// them, for other programs to read. It leaves the images as they are, and
// the XMP files of other programs.
func (t *Tags) ExportXMP(paths []string) (catalog.ExportResult, error) {
	return t.catalog.ExportXMP(paths)
}

// Versions manages the versions of images: the original, and those made by
// editing here, each a file of its own next to it.
type Versions struct {
	catalog *catalog.Catalog
}

// Of returns the versions of the image at path, itself too. An image never
// edited has none.
func (v *Versions) Of(path string) ([]catalog.Version, error) {
	return v.catalog.Versions(path)
}

// Use makes the image at path the current one of its versions, which stands
// for them all. No file changes.
func (v *Versions) Use(path string) error {
	return v.catalog.UseVersion(path)
}

// Edit saves image, changed, as a new version, which becomes the current one,
// in a new file in the same folder. It returns that. It fails if the file is
// no longer as image tells.
func (v *Versions) Edit(image library.Image, change edit.Change) (library.Image, error) {
	return v.catalog.Edit(image, change)
}

// AI manages the AI providers, each for a purpose: "describe" or "edit"
// images, and runs image reverse-prompting (description) against them.
type AI struct {
	store   *ai.Store
	library *library.Store
	prompts *prompts.Store
	catalog *catalog.Catalog
}

// Providers returns those set up for purpose, without their API keys.
func (a *AI) Providers(purpose string) (ai.Providers, error) {
	return a.store.List(purpose)
}

// Save adds a provider, or changes the one with the draft's ID.
func (a *AI) Save(purpose string, draft ai.Draft) (ai.Providers, error) {
	return a.store.Save(purpose, draft)
}

// Use makes the provider id the one in use for purpose.
func (a *AI) Use(purpose, id string) (ai.Providers, error) {
	return a.store.Use(purpose, id)
}

// Delete forgets the provider id and its API key.
func (a *AI) Delete(purpose, id string) (ai.Providers, error) {
	return a.store.Delete(purpose, id)
}

// Models asks the provider the draft describes for its models, which tests
// its address and API key.
func (a *AI) Models(ctx context.Context, purpose string, draft ai.Draft) ([]string, error) {
	return a.store.Models(ctx, purpose, draft)
}

// Describe sends the image at path to a configured "describe" AI provider and
// returns the generated description without saving it yet. Empty providerID,
// model, or promptID falls back to the active choice (or the built-in default
// prompt when none is configured).
func (a *AI) Describe(ctx context.Context, path, providerID, model, promptID string) (ai.DescribeResult, error) {
	image, err := a.library.Image(path)
	if err != nil {
		return ai.DescribeResult{}, err
	}
	var promptName, promptText string
	promptList, err := a.prompts.List(ai.Describe)
	if err != nil {
		return ai.DescribeResult{}, err
	}
	switch {
	case promptID != "":
		found := false
		for _, p := range promptList.Prompts {
			if p.ID == promptID {
				promptName, promptText, found = p.Name, p.Text, true
				break
			}
		}
		if !found {
			return ai.DescribeResult{}, errors.New(locales.ErrPromptGone())
		}
	case promptList.Active != "":
		for _, p := range promptList.Prompts {
			if p.ID == promptList.Active {
				promptName, promptText = p.Name, p.Text
				break
			}
		}
	}
	if promptText == "" {
		promptText = locales.DescribeDefaultPrompt()
	}

	data, mime, err := thumbnail.Prepare(ctx, image.Path, 2048)
	if errors.Is(err, thumbnail.ErrUnsupportedFormat) {
		return ai.DescribeResult{}, errors.New(locales.ErrAIDescribeImage())
	}
	if err != nil {
		return ai.DescribeResult{}, err
	}
	res, err := a.store.DescribeImage(ctx, providerID, model, promptText, data, mime)
	if err != nil {
		return ai.DescribeResult{}, err
	}
	res.PromptName = promptName
	return res, nil
}

// Descriptions returns all saved AI descriptions for the image at path.
func (a *AI) Descriptions(path string) ([]catalog.Description, error) {
	return a.catalog.Descriptions(path)
}

// SaveDescription saves a description bound to the image at path and returns
// all saved descriptions for that image.
func (a *AI) SaveDescription(path string, description catalog.NewDescription) ([]catalog.Description, error) {
	return a.catalog.SaveDescription(path, description)
}

// DeleteDescription deletes a saved description by ID from the image at path
// and returns the remaining descriptions.
func (a *AI) DeleteDescription(path string, id int64) ([]catalog.Description, error) {
	return a.catalog.DeleteDescription(path, id)
}

// CopyText copies text to the system clipboard.
func (a *AI) CopyText(text string) {
	copyText(text)
}

// Prompts manages the prompts for the AI models, each for a purpose, as the
// providers.
type Prompts struct {
	store *prompts.Store
}

// List returns the prompts for purpose.
func (p *Prompts) List(purpose string) (prompts.Prompts, error) {
	return p.store.List(purpose)
}

// Save adds a prompt, or changes the one with its ID.
func (p *Prompts) Save(purpose string, prompt prompts.Prompt) (prompts.Prompts, error) {
	return p.store.Save(purpose, prompt)
}

// Use makes the prompt id the one in use for purpose.
func (p *Prompts) Use(purpose, id string) (prompts.Prompts, error) {
	return p.store.Use(purpose, id)
}

// Delete deletes the prompt id.
func (p *Prompts) Delete(purpose, id string) (prompts.Prompts, error) {
	return p.store.Delete(purpose, id)
}

// ComfyUI reads ComfyUI workflow and prompt metadata from granted images.
type ComfyUI struct {
	store *library.Store
}

// Read returns the ComfyUI workflow metadata embedded in the image at path.
func (c *ComfyUI) Read(path string) (comfyui.Workflow, error) {
	image, err := c.store.Image(path)
	if err != nil {
		return comfyui.Workflow{}, err
	}
	return comfyui.ReadFile(image.Path)
}

// copyText writes text to the system clipboard; the tests replace it (e2e.go).
var copyText = func(text string) {
	mygo.Clipboard.WriteText(text)
}

// CopyText copies text to the system clipboard.
func (c *ComfyUI) CopyText(text string) {
	copyText(text)
}

// saveWorkflowFile asks the user where to export a workflow JSON; the tests
// replace it (e2e.go).
var saveWorkflowFile = func(ctx context.Context, defaultPath string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.CallerWindow(ctx),
		Title:       locales.ComfyuiExportTitle(),
		DefaultPath: defaultPath,
		ButtonLabel: locales.ComfyuiExportButton(),
		Filters: []mygo.FileFilter{
			{Name: "JSON", Extensions: []string{"json"}},
		},
	})
}

// Export saves the image's ComfyUI workflow or prompt JSON to a file chosen by
// the user, and returns the saved file's name, or empty string if canceled.
func (c *ComfyUI) Export(ctx context.Context, path, kind string) (string, error) {
	image, err := c.store.Image(path)
	if err != nil {
		return "", err
	}
	if kind != "workflow" && kind != "prompt" {
		kind = "workflow"
	}
	raw, err := comfyui.RawJSON(image.Path, kind)
	if err != nil {
		return "", err
	}
	if raw == "" {
		return "", errors.New(locales.ComfyuiNoData())
	}
	stem := strings.TrimSuffix(image.Name, filepath.Ext(image.Name))
	defaultPath := filepath.Join(filepath.Dir(image.Path), stem+"_"+kind+".json")
	target, err := saveWorkflowFile(ctx, defaultPath)
	if err != nil || target == "" {
		return "", err
	}
	if err := atomicfile.Write(target, []byte(raw+"\n")); err != nil {
		return "", err
	}
	return filepath.Base(target), nil
}

// secrets keeps the API keys; the tests, which must leave the user's keychain
// alone, replace it (e2e.go).
var secrets ai.Secrets = mygo.Secrets

func main() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
	store, err := library.Open(filepath.Join(dir, "folders.json"))
	if err != nil {
		log.Fatal(err)
	}
	// Opens its file when first used, not here: `mygo generate` runs main.
	cat := catalog.New(filepath.Join(dir, "catalog.db"), store)
	promptStore := prompts.New(filepath.Join(dir, "prompts.json"))
	mygo.Bind(&Library{store: store, catalog: cat})
	mygo.Bind(&Tags{catalog: cat})
	mygo.Bind(&Versions{catalog: cat})
	mygo.Bind(&ComfyUI{store: store})
	mygo.Bind(&AI{store: ai.New(filepath.Join(dir, "ai.json"), secrets), library: store, prompts: promptStore, catalog: cat})
	mygo.Bind(&Prompts{store: promptStore})
	mygo.Bind(Permissions{})
	// The page shows images from local-image://localhost/?path=…, and their
	// thumbnails from local-image://localhost/thumbnail?path=…, and the
	// system's icons of folders from local-image://localhost/icon?path=…
	cache, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		log.Fatal(err)
	}
	images := http.NewServeMux()
	images.Handle("/{$}", store)
	images.Handle("/thumbnail", thumbnail.New(filepath.Join(cache, "thumbnails"), store))
	images.Handle("/icon", store.Icons(mygo.Shell.FileIcon))
	if err := mygo.Protocol.Handle("local-image", images); err != nil {
		log.Fatal(err)
	}

	mygo.App.WhenReady(func() {
		opts := mygo.WindowOptions{
			Title:     "JingHua",
			Width:     1200,
			Height:    760,
			MinWidth:  900,
			MinHeight: 480,
			// The panes reach the top edge, under the window controls: the
			// bars at their top keep clear of them with the
			// --mygo-titlebar-* variables.
			TitleBarStyle: mygo.TitleBarHiddenInset,
			// On macOS. Placed so, the window controls are in the middle of
			// --mygo-titlebar-height, in line with what the bars hold;
			// where the system puts them, they are above it.
			TrafficLightPosition: &mygo.Point{X: 19, Y: 19},
			// The page's --bg in src/style.css, until it paints.
			BackgroundColor: "light-dark(#ffffff, #1b1c1f)",
			// Opens where the user left it last time.
			StateKey: "main",
			// The frontend: devUrl during `mygo dev`, frontendDist
			// embedded by `mygo build` otherwise (see mygo.config.ts).
			URL: "/",
		}
		mygo.NewWindow(opts)
	})
	err = mygo.App.Run()
	cat.Close()
	if err != nil {
		log.Fatal(err)
	}
}
