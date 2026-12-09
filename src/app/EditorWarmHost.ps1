param([Parameter(Mandatory=$true)][ValidatePattern('^[a-f0-9]{32}$')][string]$Session)
# One STA process, one request. No media, HWND, timer or audio worker exists
# during warmup. NativeEditor remains the sole owner after acceptance.
$ErrorActionPreference='Stop'
$ProgressPreference='SilentlyContinue'
[Console]::InputEncoding=[Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)
try {
  if($PSVersionTable.PSVersion.Major -ne 5 -or [Environment]::Version.Major -ne 4 -or [Threading.Thread]::CurrentThread.ApartmentState -ne 'STA'){throw 'Windows PowerShell 5.1 STA is required'}
  Add-Type -AssemblyName PresentationFramework,PresentationCore,WindowsBase,System.Xaml,System.Windows.Forms
  [void][Reflection.Assembly]::Load([IO.File]::ReadAllBytes((Join-Path $PSScriptRoot 'ClipRec.Interop.dll')))
  if(-not ('ClipRecEditorBuild' -as [type]) -or -not ('ClipRecPlaybackPresenter' -as [type]) -or -not ('ClipRecZoomModel' -as [type])){throw 'Precompiled editor components are unavailable'}
  $sha=[Security.Cryptography.SHA256]::Create()
  try {
    $playback=[BitConverter]::ToString($sha.ComputeHash([IO.File]::ReadAllBytes((Join-Path $PSScriptRoot 'EditorPlayback.cs')))).Replace('-','')
    $zoom=[BitConverter]::ToString($sha.ComputeHash([IO.File]::ReadAllBytes((Join-Path $PSScriptRoot 'EditorZoom.cs')))).Replace('-','')
  } finally {$sha.Dispose()}
  if($playback -ne [ClipRecEditorBuild]::PlaybackSha256 -or $zoom -ne [ClipRecEditorBuild]::ZoomSha256){throw 'Precompiled editor source fingerprint mismatch'}
  $reader=[Xml.XmlNodeReader]::new([xml][IO.File]::ReadAllText((Join-Path $PSScriptRoot 'EditorLayout.xaml'),[Text.Encoding]::UTF8))
  try {$warmWindow=[Windows.Markup.XamlReader]::Load($reader)} finally {$reader.Dispose()}
  if($warmWindow.IsVisible -or [Windows.Interop.WindowInteropHelper]::new($warmWindow).Handle -ne [IntPtr]::Zero -or $null -ne $warmWindow.FindName('Media').Source){throw 'Warmup must not create a media source or native window'}
  $warmWindow.Close();$warmWindow=$null
  [Console]::WriteLine('CLIPREC-WARM '+$Session+' ready')
  $line=[Console]::ReadLine()
  if($null -eq $line){exit 0}
  if($line.Length -gt 65536){throw 'Warm editor request is too large'}
  $request=$line|ConvertFrom-Json
  if($null -eq $request -or $request -is [Array]){throw 'Warm editor request must be an object'}
  $names=@('VideoPath','OutputDir','ClipRecExe','ReadySignal','EditorConfigPath','LogPath')
  if(@($request.PSObject.Properties).Count -ne $names.Count){throw 'Unexpected warm editor request fields'}
  $parameters=@{}
  foreach($name in $names){
    $property=$request.PSObject.Properties[$name]
    if($null -eq $property -or $property.Value -isnot [string]){throw ('Invalid warm editor field: '+$name)}
    $parameters[$name]=[string]$property.Value
  }
  if([string]::IsNullOrWhiteSpace($parameters.VideoPath) -or [string]::IsNullOrWhiteSpace($parameters.OutputDir) -or [string]::IsNullOrWhiteSpace($parameters.ClipRecExe)){throw 'Missing warm editor path'}
  if(-not [IO.File]::Exists($parameters.VideoPath)){throw 'Warm editor source is unavailable'}
  $native=Join-Path $PSScriptRoot 'NativeEditor.ps1'
  if(-not [IO.File]::Exists($native)){throw 'NativeEditor.ps1 is unavailable'}
  $logPath=[IO.Path]::GetFullPath($parameters.LogPath)
  if([string]::IsNullOrWhiteSpace($parameters.LogPath) -or [string]::Equals($logPath,[IO.Path]::GetFullPath($parameters.VideoPath),[StringComparison]::OrdinalIgnoreCase)){throw 'Invalid independent editor log path'}
  $stream=[IO.File]::Open($logPath,[IO.FileMode]::Create,[IO.FileAccess]::Write,[IO.FileShare]::ReadWrite)
  $nativeLog=[IO.StreamWriter]::new($stream,[Text.UTF8Encoding]::new($false));$nativeLog.AutoFlush=$true
  $parameters.Remove('LogPath')
} catch {
  # Never use the NativeEditor trap or MessageBox for a speculative warmup.
  [Console]::Error.WriteLine('editor warmup failed: '+($_|Out-String))
  exit 1
}
# Parameter splatting passes strings as data; no request text is evaluated.
# Accepted is emitted before invocation. Any normal editor error belongs to
# NativeEditor and must not trigger a second cold editor window.
try {
  [Console]::WriteLine('CLIPREC-WARM '+$Session+' accepted')
  # The consumed editor must outlive its parent's pipe readers, just as the
  # cold editor does. Both explicit Console logs and PowerShell streams now
  # belong to its own file handle, not a relay in the Go host.
  [Console]::SetOut($nativeLog);[Console]::SetError($nativeLog)
  & $native @parameters *>&1 | ForEach-Object {$nativeLog.WriteLine([string]$_)}
} finally {$nativeLog.Flush();$nativeLog.Dispose()}
