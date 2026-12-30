<p align="center"><img src="resources/icon.png" width="96" alt="JingHua app icon"></p>
<h1 align="center">JingHua</h1>
<p align="center"><strong>A desktop app for browsing, organizing, and editing local images, with a built-in ComfyUI workflow viewer.</strong></p>
<p align="center">English · <a href="README.md">简体中文</a></p>

## Why JingHua?

**From reference images to prompts and edits.** JingHua already reads embedded ComfyUI prompts and generation settings, and lets you configure AI providers and prompt templates. Two AI features are planned: **image-to-prompt**, which generates a description or prompt from a reference image, and **AI image editing**, which changes an image based on text instructions. Neither is available yet.

Keep your photos, reference images, and generated images in their existing folders. Tags and version relationships stay local, and basic edits save as new files without overwriting the originals.

## Features

- **Browse the gallery.** Click a thumbnail to see details. Double-click or press Enter to open the full image. Use the circles on thumbnails to select several images and press Esc to clear the selection.
- **Find images.** Search the current list by filename or tag, include subfolders, and sort by modification time, name, or size. Drag the slider at the bottom right to resize thumbnails.
- **Organize with tags:** Group and color tags, apply them in batches, filter by multiple tags, and merge tags. XMP export is implemented, but its button is currently hidden by default.
- **Edit without overwriting originals:** Rotate, flip, or crop JPEGs and static PNGs. Save each edit as a new version alongside the original and choose which version is current.
- **Inspect ComfyUI workflows:** Read prompts, models, LoRAs, and sampler settings from images with embedded workflow metadata. View, copy, or export the full JSON.
- **Configure AI providers:** Set up providers, test connections, and save prompt templates. Generating prompts from images is not yet available.

## Roadmap

These features are planned but not yet available. No release dates have been set.

- **Image categories:** Organize images into categories in addition to using tags.
- **Hide sensitive images:** Keep selected images out of everyday browsing.
- **AI image-to-prompt:** Use a configured AI provider to generate descriptions or prompts from images.
- **AI image editing:** Modify images using text instructions through a configured AI provider.
- **Remote libraries:** Browse images over SMB and WebDAV, including libraries hosted on a NAS.

## Run from source

JingHua uses [MyGo](https://mygo.run/docs/getting-started), with Vite and TypeScript for the frontend. Install Go (see `go.mod` for the required version) and Bun, then run:

```bash
bun install
bun run dev
```

Run `go tool mygo doctor` to check your development environment, `bun run build` to package the app, or `bun run test` to check generated translations and run the Go and frontend tests. The UI follows the system language and supports English and Simplified Chinese.

## License

GPL-3.0. See [LICENSE](LICENSE).
