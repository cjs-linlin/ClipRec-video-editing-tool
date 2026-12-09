$ErrorActionPreference='Stop'
$appRoot=$PSScriptRoot
$project=[IO.Path]::GetFullPath((Join-Path $appRoot '..\..'))
$output=[IO.Path]::GetFullPath((Join-Path $project 'dist\release'))
$package=Join-Path $output 'ClipRec'
# Explicit allowlist: never archive personal recordings, configuration, logs,
# toolchains, test caches, or unknown files from a previously used output.
$runtime=@('ClipRec.exe','ClipRec.Interop.dll','ClipRec.ico','NativeEditor.ps1','EditorWarmHost.ps1','EditorLayout.xaml','EditorBehavior.ps1','EditorSettings.ps1','EditorPlayback.cs','EditorZoom.cs','EditorZoom.ps1','AudioSettings.ps1','JsonArray.ps1','ClipModel.ps1','CropModel.ps1','Start-ClipRec.cmd','Install-FFmpeg.ps1','assets\demo.mp4','assets\editor-logo.png','tools\ffmpeg.exe','tools\ffprobe.exe','licenses\FFmpeg-GPLv3.txt','licenses\README.txt')
$mapping=@(foreach($relative in $runtime){[pscustomobject]@{source=(Join-Path $appRoot $relative);relative=$relative}})
$mapping+= [pscustomobject]@{source=(Join-Path $appRoot 'packaging\README.txt');relative='README.txt'}
foreach($entry in $mapping){if(-not (Test-Path -LiteralPath $entry.source -PathType Leaf)){throw ('Missing runtime file: '+$entry.relative)}}
$sourceCommit=(& git -C $project rev-parse HEAD).Trim()
if($LASTEXITCODE -ne 0){throw 'Cannot determine source commit'}
[void][IO.Directory]::CreateDirectory($package)
$manifest=@()
foreach($entry in $mapping){
  $destination=Join-Path $package $entry.relative
  [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($destination))
  Copy-Item -LiteralPath $entry.source -Destination $destination -Force
  $hash=(Get-FileHash -LiteralPath $entry.source -Algorithm SHA256).Hash
  if((Get-FileHash -LiteralPath $destination -Algorithm SHA256).Hash -ne $hash){throw ('Package copy mismatch: '+$entry.relative)}
  $manifest+= [ordered]@{path=$entry.relative.Replace('\','/');sha256=$hash;bytes=(Get-Item -LiteralPath $destination).Length}
}
$buildInfo=@(& (Join-Path $appRoot 'tools\ffmpeg.exe') -version)
if($LASTEXITCODE -ne 0){throw 'FFmpeg version check failed'}
$infoPath=Join-Path $package 'licenses\FFmpeg-build.txt'
[IO.File]::WriteAllText($infoPath,($buildInfo -join "`n")+"`n",[Text.UTF8Encoding]::new($false))
$manifest+= [ordered]@{path='licenses/FFmpeg-build.txt';sha256=(Get-FileHash -LiteralPath $infoPath -Algorithm SHA256).Hash;bytes=(Get-Item -LiteralPath $infoPath).Length}
$metadata=[ordered]@{sourceCommit=$sourceCommit;platform='Windows x64';entryPoint='ClipRec.exe';files=$manifest}
$manifestPath=Join-Path $package 'manifest-sha256.json'
[IO.File]::WriteAllText($manifestPath,($metadata|ConvertTo-Json -Depth 5).Replace("`r`n","`n")+"`n",[Text.UTF8Encoding]::new($false))
Add-Type -AssemblyName System.IO.Compression,System.IO.Compression.FileSystem
$zipPath=Join-Path $output 'ClipRec-Windows-x64.zip'
$temporary=Join-Path $output ('ClipRec-building-'+[Guid]::NewGuid().ToString('N')+'.zip')
try {
  $stream=[IO.File]::Open($temporary,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write,[IO.FileShare]::None)
  try {
    $archive=[IO.Compression.ZipArchive]::new($stream,[IO.Compression.ZipArchiveMode]::Create,$true)
    try {
      foreach($relative in @($manifest|ForEach-Object {$_.path})+@('manifest-sha256.json')){
        [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive,(Join-Path $package $relative),('ClipRec/'+$relative),[IO.Compression.CompressionLevel]::Optimal)
      }
    } finally {$archive.Dispose()}
  } finally {$stream.Dispose()}
  Move-Item -LiteralPath $temporary -Destination $zipPath -Force
} finally {if(Test-Path -LiteralPath $temporary){Remove-Item -LiteralPath $temporary -Force}}
$zipHash=(Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash
[IO.File]::WriteAllText((Join-Path $output 'SHA256SUMS.txt'),($zipHash+'  ClipRec-Windows-x64.zip'+"`n"),[Text.Encoding]::ASCII)
[pscustomobject]@{directory=$package;zip=$zipPath;sha256=$zipHash;files=$manifest.Count+1;sourceCommit=$sourceCommit}|ConvertTo-Json
