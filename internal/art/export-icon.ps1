# Render the icon's filled paths and user-space gradients using Windows WPF.
# Run with pwsh -STA -File .\internal\art\export-icon.ps1 after editing the SVG.
$Source = Join-Path $PSScriptRoot 'WallpaperFlow.svg'
$Output = Join-Path $PSScriptRoot 'WallpaperFlow.png'
$Size = 1024
$ErrorActionPreference='Stop'
Add-Type -AssemblyName PresentationCore
[xml]$svg=Get-Content -Raw -LiteralPath $Source
$brushes=@{}
foreach($g in $svg.svg.defs.linearGradient){
 $brush=[Windows.Media.LinearGradientBrush]::new()
 $brush.MappingMode='Absolute'
 $brush.StartPoint=[Windows.Point]::new([double]$g.x1,[double]$g.y1)
 $brush.EndPoint=[Windows.Point]::new([double]$g.x2,[double]$g.y2)
 foreach($s in $g.stop){
  $brush.GradientStops.Add([Windows.Media.GradientStop]::new([Windows.Media.ColorConverter]::ConvertFromString($s.'stop-color'), [double]$s.offset))
 }
 $brushes[$g.id]=$brush
}
$visual=[Windows.Media.DrawingVisual]::new()
$dc=$visual.RenderOpen()
$dc.PushTransform([Windows.Media.ScaleTransform]::new($Size/100,$Size/100))
foreach($p in $svg.svg.path){
 $id=$p.fill -replace 'url\(#(.+)\)','$1'
 if(!$brushes.ContainsKey($id)){throw "Unknown brush $id"}
 $dc.DrawGeometry($brushes[$id],$null,[Windows.Media.Geometry]::Parse($p.d))
}
$dc.Close()
$bitmap=[Windows.Media.Imaging.RenderTargetBitmap]::new($Size,$Size,96,96,[Windows.Media.PixelFormats]::Pbgra32)
$bitmap.Render($visual)
$encoder=[Windows.Media.Imaging.PngBitmapEncoder]::new()
$encoder.Frames.Add([Windows.Media.Imaging.BitmapFrame]::Create($bitmap))
$file=[IO.File]::Create($Output)
try{$encoder.Save($file)}finally{$file.Dispose()}

# Windows accepts PNG frames inside a 32-bit ICO. Downsample from the
# same premultiplied bitmap to preserve antialiasing around the cutouts.
$sizes = 16,20,24,32,40,48,64,128,256
$data = [IO.MemoryStream]::new()
$writer = [IO.BinaryWriter]::new($data)
try {
    $writer.Write([uint16]0)
    $writer.Write([uint16]1)
    $writer.Write([uint16]$sizes.Count)
    $offset = 6 + 16 * $sizes.Count
    foreach ($n in $sizes) {
        $scale = [Windows.Media.ScaleTransform]::new($n/$Size, $n/$Size)
        $scaled = [Windows.Media.Imaging.TransformedBitmap]::new($bitmap, $scale)
        $frame = [Windows.Media.Imaging.PngBitmapEncoder]::new()
        $frame.Frames.Add([Windows.Media.Imaging.BitmapFrame]::Create($scaled))
        $buffer = [IO.MemoryStream]::new()
        try {
            $frame.Save($buffer)
            $writer.Write([byte]($n % 256))
            $writer.Write([byte]($n % 256))
            $writer.Write([uint16]0)
            $writer.Write([uint16]1)
            $writer.Write([uint16]32)
            $writer.Write([uint32]$buffer.Length)
            $writer.Write([uint32]$offset)
            $cursor = $data.Position
            $data.Position = $offset
            $buffer.WriteTo($data)
            $offset = $data.Position
            $data.Position = $cursor
        } finally { $buffer.Dispose() }
    }
    [IO.File]::WriteAllBytes((Join-Path $PSScriptRoot 'WallpaperFlow.ico'), $data.ToArray())
} finally { $writer.Dispose() }
