// The MyGo CLI is pinned as a Go tool (go.mod), not the mygo-cli npm package,
// so this is a plain object rather than defineConfig({...}).
export default {
  name: "JingHua",
  // Reverse DNS of a domain we own (eduardoqian.com). macOS keys
  // permissions, preferences and Keychain items by it: don't change it once
  // the app is in users' hands.
  identifier: "com.eduardoqian.jinghua",
  version: "0.1.0",
  // `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
  // buildCommand and embeds frontendDist into the app.
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  // The app shows the system's language of those in locales/, else English.
  i18n: { dir: "locales", source: "en" },
  out: "build",
  macos: {
    // What macOS shows when the app first reads a folder it protects; in
    // Chinese, resources/darwin/zh-Hans.lproj/InfoPlist.strings.
    infoPlist: {
      NSDesktopFolderUsageDescription: "JingHua reads the pictures in the Desktop folders you grant it.",
      NSDocumentsFolderUsageDescription: "JingHua reads the pictures in the Documents folders you grant it.",
      NSDownloadsFolderUsageDescription: "JingHua reads the pictures in the Downloads folders you grant it.",
      NSRemovableVolumesUsageDescription: "JingHua reads the pictures on the removable disks you grant it.",
      NSNetworkVolumesUsageDescription: "JingHua reads the pictures on the network disks you grant it.",
    },
  },
  // Phones: `mygo dev -platform ios` and `-platform android` run the app on a
  // simulator, an emulator or a device (`mygo devices` lists them, and
  // `mygo doctor` tells what is missing). What devices and stores need:
  // ios: { team: "ABCDE12345", infoPlist: { NSCameraUsageDescription: "Scan receipts." } },
  // android: { keystore: "upload.jks", keyAlias: "upload", permissions: ["CAMERA"] },
};
