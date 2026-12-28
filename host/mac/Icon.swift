import AppKit

// Rasterize the web wordmark symbol into the standard macOS icon sizes at build time.
let args = CommandLine.arguments
let logo = NSImage(contentsOfFile: args[1])!
for points in [16, 32, 128, 256, 512] {
  for scale in [1, 2] {
    let side = points * scale
    let rep = NSBitmapImageRep(
      bitmapDataPlanes: nil, pixelsWide: side, pixelsHigh: side, bitsPerSample: 8,
      samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
      bytesPerRow: 0, bitsPerPixel: 0)!
    let context = NSGraphicsContext(bitmapImageRep: rep)!
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = context
    let unit = CGFloat(side) / 1024
    context.cgContext.scaleBy(x: unit, y: unit)
    let tile = NSBezierPath(
      roundedRect: NSRect(x: 100, y: 100, width: 824, height: 824), xRadius: 185, yRadius: 185)
    let shadow = NSShadow()
    shadow.shadowColor = NSColor.black.withAlphaComponent(0.22)
    shadow.shadowBlurRadius = CGFloat(side) * 0.025
    shadow.shadowOffset = NSSize(width: 0, height: -CGFloat(side) * 0.014)
    NSGraphicsContext.saveGraphicsState()
    shadow.set()
    NSColor.white.setFill()
    tile.fill()
    NSGraphicsContext.restoreGraphicsState()
    logo.draw(in: NSRect(x: 176, y: 176, width: 672, height: 672))
    NSGraphicsContext.restoreGraphicsState()
    let suffix = scale == 2 ? "@2x" : ""
    let file = "\(args[2])/icon_\(points)x\(points)\(suffix).png"
    try rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: file))
  }
}
