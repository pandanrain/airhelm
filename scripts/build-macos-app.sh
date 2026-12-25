#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-$(git -C "$ROOT_DIR" describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo 0.0.0)}"
ARCH="${ARCH:-$(uname -m)}"
if [ "$ARCH" = "x86_64" ]; then
  GOARCH="amd64"
  SWIFT_TARGET="x86_64-apple-macos13.0"
elif [ "$ARCH" = "arm64" ] || [ "$ARCH" = "aarch64" ]; then
  GOARCH="arm64"
  SWIFT_TARGET="arm64-apple-macos13.0"
else
  echo "Unsupported macOS arch: $ARCH" >&2
  exit 1
fi

OUT_DIR="${OUT_DIR:-$ROOT_DIR/bin/desktop}"
APP_DIR="$OUT_DIR/Airhelm.app"
DMG_PATH="$OUT_DIR/Airhelm-darwin-${GOARCH}.dmg"

mkdir -p "$OUT_DIR" "$OUT_DIR/.tmp"
export TMPDIR="$OUT_DIR/.tmp"
trap 'rm -rf "$OUT_DIR/.tmp"' EXIT

if [ -z "${AIRHELM_BIN:-}" ]; then
  AIRHELM_BIN="$ROOT_DIR/bin/airhelm-darwin-${GOARCH}"
  echo "▸ Building airhelm core binary (darwin/${GOARCH})..."
  COMMIT="$(git -C "$ROOT_DIR" rev-parse --short HEAD 2>/dev/null || echo unknown)"
  (cd "$ROOT_DIR" && CGO_ENABLED=0 GOOS=darwin GOARCH="$GOARCH" go build -trimpath \
    -ldflags="-s -w -X main.buildVersion=${VERSION} -X main.buildCommit=${COMMIT}" \
    -o "$AIRHELM_BIN" ./cmd/airhelm)
elif [ ! -x "$AIRHELM_BIN" ]; then
  echo "Specified AIRHELM_BIN is not executable: $AIRHELM_BIN" >&2
  exit 1
fi

echo "▸ Generating Airhelm.icns app icon..."
rm -rf "$APP_DIR"
mkdir -p "$APP_DIR/Contents/MacOS" "$APP_DIR/Contents/Resources"
swift - "$APP_DIR/Contents/Resources/Airhelm.icns" <<'SWIFT'
import AppKit
import Foundation

let outPath = CommandLine.arguments[1]

func renderPNG(px: Int) -> Data {
    let s = CGFloat(px)
    let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil,
        pixelsWide: px,
        pixelsHigh: px,
        bitsPerSample: 8,
        samplesPerPixel: 4,
        hasAlpha: true,
        isPlanar: false,
        colorSpaceName: .deviceRGB,
        bytesPerRow: 0,
        bitsPerPixel: 0
    )!
    rep.size = NSSize(width: px, height: px)
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)

    let pad = s * 0.08
    let rect = NSRect(x: pad, y: pad, width: s - pad * 2, height: s - pad * 2)
    let bg = NSBezierPath(roundedRect: rect, xRadius: s * 0.22, yRadius: s * 0.22)
    NSColor(calibratedRed: 0.05, green: 0.05, blue: 0.07, alpha: 1.0).setFill()
    bg.fill()

    NSColor.white.setStroke()
    let center = NSPoint(x: s * 0.5, y: s * 0.5)
    let r = s * 0.145
    let ring = NSBezierPath(ovalIn: NSRect(x: center.x - r, y: center.y - r, width: r * 2, height: r * 2))
    ring.lineWidth = s * 0.055
    ring.stroke()

    let spokes = NSBezierPath()
    spokes.lineWidth = s * 0.052
    spokes.lineCapStyle = .round
    for i in 0..<8 {
        let angle = Double(i) * (.pi / 4.0)
        let r1 = s * 0.145
        let r2 = s * 0.305
        spokes.move(to: NSPoint(x: center.x + CGFloat(cos(angle)) * r1, y: center.y + CGFloat(sin(angle)) * r1))
        spokes.line(to: NSPoint(x: center.x + CGFloat(cos(angle)) * r2, y: center.y + CGFloat(sin(angle)) * r2))
    }
    spokes.stroke()

    NSGraphicsContext.restoreGraphicsState()
    return rep.representation(using: .png, properties: [:])!
}

func appendBE32(_ data: inout Data, _ value: UInt32) {
    var be = value.bigEndian
    withUnsafeBytes(of: &be) { data.append(contentsOf: $0) }
}

let entries: [(String, Int)] = [
    ("ic07", 128),
    ("ic08", 256),
    ("ic09", 512),
    ("ic10", 1024)
]

var body = Data()
for (tag, px) in entries {
    let png = renderPNG(px: px)
    body.append(tag.data(using: .ascii)!)
    appendBE32(&body, UInt32(8 + png.count))
    body.append(png)
}

var icns = Data()
icns.append("icns".data(using: .ascii)!)
appendBE32(&icns, UInt32(8 + body.count))
icns.append(body)
try! icns.write(to: URL(fileURLWithPath: outPath))
SWIFT

echo "▸ Compiling macOS desktop app (${SWIFT_TARGET})..."
swiftc -O -target "$SWIFT_TARGET" \
  "$ROOT_DIR/desktop/macos/AirhelmDesktop.swift" \
  -framework AppKit -framework CoreImage -framework Foundation -framework WebKit \
  -o "$APP_DIR/Contents/MacOS/AirhelmDesktop"

cp "$AIRHELM_BIN" "$APP_DIR/Contents/MacOS/airhelm"
chmod +x "$APP_DIR/Contents/MacOS/AirhelmDesktop" "$APP_DIR/Contents/MacOS/airhelm"

cat > "$APP_DIR/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleLocalizations</key>
  <array>
    <string>zh_CN</string>
    <string>en</string>
  </array>
  <key>CFBundleExecutable</key>
  <string>AirhelmDesktop</string>
  <key>CFBundleIconFile</key>
  <string>Airhelm</string>
  <key>CFBundleIdentifier</key>
  <string>io.airhelm.desktop</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>Airhelm</string>
  <key>CFBundleDisplayName</key>
  <string>Airhelm</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsLocalNetworking</key>
    <true/>
  </dict>
</dict>
</plist>
PLIST

if [ -n "${APPLE_SIGN_IDENTITY:-}" ]; then
  echo "▸ Signing Airhelm.app with Apple Developer identity..."
  codesign --force --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$APP_DIR/Contents/MacOS/airhelm"
  codesign --force --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$APP_DIR/Contents/MacOS/AirhelmDesktop"
  codesign --force --options runtime --timestamp --sign "$APPLE_SIGN_IDENTITY" "$APP_DIR"
else
  echo "▸ Ad-hoc signing Airhelm.app (set APPLE_SIGN_IDENTITY for Apple notarized builds)..."
  codesign --force --sign - "$APP_DIR/Contents/MacOS/airhelm"
  codesign --force --sign - "$APP_DIR/Contents/MacOS/AirhelmDesktop"
  codesign --force --sign - "$APP_DIR"
fi

echo "▸ Verifying Airhelm.app code signature..."
codesign --verify --deep --strict "$APP_DIR"

ZIP_PATH="$OUT_DIR/Airhelm-darwin-${GOARCH}.zip"
rm -f "$ZIP_PATH"
echo "▸ Packaging macOS app archive ($ZIP_PATH)..."
ditto -c -k --sequesterRsrc --keepParent "$APP_DIR" "$ZIP_PATH"

echo "▸ Packaging DMG ($DMG_PATH)..."
DMG_STAGE="$(mktemp -d "$OUT_DIR/.tmp/dmg.XXXXXX")"
DMG_RW_PATH="$OUT_DIR/.tmp/Airhelm-rw.dmg"
DMG_BG_PATH="$DMG_STAGE/.background/dmg-bg.png"
mkdir -p "$DMG_STAGE/.background"
cp -R "$APP_DIR" "$DMG_STAGE/Airhelm.app"
ln -s /Applications "$DMG_STAGE/Applications"

swift - "$DMG_BG_PATH" <<'SWIFT'
import AppKit
import Foundation

let outPath = CommandLine.arguments[1]
let width: CGFloat = 620
let height: CGFloat = 380
let scale: CGFloat = 2
let pxW = Int(width * scale)
let pxH = Int(height * scale)

let rep = NSBitmapImageRep(
    bitmapDataPlanes: nil,
    pixelsWide: pxW,
    pixelsHigh: pxH,
    bitsPerSample: 8,
    samplesPerPixel: 4,
    hasAlpha: true,
    isPlanar: false,
    colorSpaceName: .deviceRGB,
    bytesPerRow: 0,
    bitsPerPixel: 0
)!
rep.size = NSSize(width: width, height: height)

NSGraphicsContext.saveGraphicsState()
let ctx = NSGraphicsContext(bitmapImageRep: rep)!
NSGraphicsContext.current = ctx
let cg = ctx.cgContext

// Subtle vertical light background gradient
let colors = [
    NSColor(calibratedRed: 0.945, green: 0.957, blue: 0.973, alpha: 1.0).cgColor,
    NSColor(calibratedRed: 0.985, green: 0.988, blue: 0.996, alpha: 1.0).cgColor
] as CFArray
if let grad = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: colors, locations: [0.0, 1.0]) {
    cg.drawLinearGradient(grad, start: CGPoint(x: 0, y: 0), end: CGPoint(x: 0, y: height), options: [])
}

// Header text (AppKit origin is bottom-left)
let titleStyle = NSMutableParagraphStyle()
titleStyle.alignment = .center
let titleAttrs: [NSAttributedString.Key: Any] = [
    .font: NSFont.systemFont(ofSize: 22, weight: .semibold),
    .foregroundColor: NSColor(calibratedRed: 0.059, green: 0.090, blue: 0.165, alpha: 1.0),
    .paragraphStyle: titleStyle
]
("Install Airhelm" as NSString).draw(in: NSRect(x: 0, y: 314, width: width, height: 32), withAttributes: titleAttrs)

let subAttrs: [NSAttributedString.Key: Any] = [
    .font: NSFont.systemFont(ofSize: 13, weight: .regular),
    .foregroundColor: NSColor(calibratedRed: 0.392, green: 0.455, blue: 0.545, alpha: 1.0),
    .paragraphStyle: titleStyle
]
("Drag Airhelm to Applications" as NSString).draw(in: NSRect(x: 0, y: 288, width: width, height: 22), withAttributes: subAttrs)

// Center directional arrow between icon slots (Finder y=195 -> AppKit y=185)
let arrowY: CGFloat = 188
let arrowPath = NSBezierPath()
arrowPath.lineWidth = 2.6
arrowPath.lineCapStyle = .round
arrowPath.lineJoinStyle = .round
arrowPath.move(to: NSPoint(x: 268, y: arrowY))
arrowPath.line(to: NSPoint(x: 350, y: arrowY))
arrowPath.move(to: NSPoint(x: 339, y: arrowY + 10))
arrowPath.line(to: NSPoint(x: 351, y: arrowY))
arrowPath.line(to: NSPoint(x: 339, y: arrowY - 10))
NSColor(calibratedRed: 0.580, green: 0.639, blue: 0.722, alpha: 1.0).setStroke()
arrowPath.stroke()

// Footer hint
let footerAttrs: [NSAttributedString.Key: Any] = [
    .font: NSFont.systemFont(ofSize: 11.5, weight: .regular),
    .foregroundColor: NSColor(calibratedRed: 0.580, green: 0.639, blue: 0.722, alpha: 1.0),
    .paragraphStyle: titleStyle
]
("Then open Airhelm from Applications to get started." as NSString).draw(in: NSRect(x: 0, y: 40, width: width, height: 20), withAttributes: footerAttrs)

NSGraphicsContext.restoreGraphicsState()
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: outPath))
SWIFT

rm -f "$DMG_PATH" "$DMG_RW_PATH"
if hdiutil create -volname "Airhelm" -srcfolder "$DMG_STAGE" -ov -format UDRW -fs HFS+ "$DMG_RW_PATH" >/dev/null 2>&1; then
  MOUNT_DIR="$(hdiutil attach -readwrite -noverify -noautoopen "$DMG_RW_PATH" 2>/dev/null | awk -F'\t' '/\/Volumes\//{print $NF; exit}')"
  if [ -n "$MOUNT_DIR" ] && command -v osascript >/dev/null 2>&1; then
    if ! osascript <<APPLESCRIPT >/dev/null 2>&1
tell application "Finder"
  tell disk "Airhelm"
    open
    set current view of container window to icon view
    set toolbar visible of container window to false
    set statusbar visible of container window to false
    set the bounds of container window to {200, 120, 820, 500}
    set viewOptions to the icon view options of container window
    set arrangement of viewOptions to not arranged
    set icon size of viewOptions to 108
    set text size of viewOptions to 13
    set background picture of viewOptions to file ".background:dmg-bg.png"
    set position of item "Airhelm.app" of container window to {185, 195}
    set position of item "Applications" of container window to {435, 195}
    close
    open
    update without registering applications
    delay 1
  end tell
end tell
APPLESCRIPT
    then
      echo "⚠️  Skipped Finder layout styling (headless session); DMG contents remain valid"
    fi
    sync
    hdiutil detach "$MOUNT_DIR" >/dev/null 2>&1 || hdiutil detach -force "$MOUNT_DIR" >/dev/null 2>&1 || true
  fi
  if hdiutil convert "$DMG_RW_PATH" -format UDZO -imagekey zlib-level=9 -o "$DMG_PATH" >/dev/null 2>&1; then
    if [ -n "${APPLE_SIGN_IDENTITY:-}" ]; then
      codesign --force --timestamp --sign "$APPLE_SIGN_IDENTITY" "$DMG_PATH"
      if [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then
        echo "▸ Submitting DMG for Apple notarization..."
        xcrun notarytool submit "$DMG_PATH" --keychain-profile "$APPLE_NOTARY_PROFILE" --wait
        xcrun stapler staple "$DMG_PATH"
      fi
    fi
    echo "✓ Built macOS installer:   $DMG_PATH"
  else
    echo "⚠️  Skipped DMG compression; use $ZIP_PATH or $APP_DIR"
  fi
  rm -f "$DMG_RW_PATH"
else
  echo "⚠️  Skipped DMG packaging (hdiutil unavailable in this environment); use $ZIP_PATH or $APP_DIR"
fi
rm -rf "$DMG_STAGE"

echo "✓ Built macOS desktop app: $APP_DIR"
echo "✓ Built macOS zip archive: $ZIP_PATH"
