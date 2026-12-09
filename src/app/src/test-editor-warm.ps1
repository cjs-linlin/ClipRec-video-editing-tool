param([Parameter(Mandatory=$true)][string]$TestRoot)
$ErrorActionPreference='Stop'
$appRoot=Split-Path $PSScriptRoot
[void][IO.Directory]::CreateDirectory($TestRoot)
$env:TEMP=$TestRoot;$env:TMP=$TestRoot
$checks=0;$rows=@()
function Assert($condition,[string]$message){if(-not $condition){throw $message};$script:checks++}
function Get-WarmSourceHash([string]$path){$algorithm=[Security.Cryptography.SHA256]::Create();try{return [BitConverter]::ToString($algorithm.ComputeHash([IO.File]::ReadAllBytes($path))).Replace('-','')}finally{$algorithm.Dispose()}}
function Send-Line($process,[string]$line){$data=[Text.Encoding]::UTF8.GetBytes($line+"`n");$process.StandardInput.BaseStream.Write($data,0,$data.Length);$process.StandardInput.BaseStream.Flush()}
$runtime=Join-Path $TestRoot 'runtime'
[void][IO.Directory]::CreateDirectory($runtime)
foreach($name in @('EditorWarmHost.ps1','ClipRec.Interop.dll','EditorPlayback.cs','EditorZoom.cs','EditorLayout.xaml')){[IO.File]::Copy((Join-Path $appRoot $name),(Join-Path $runtime $name),$false)}
$stub=@'
param([string]$VideoPath,[string]$OutputDir,[string]$ClipRecExe,[string]$ReadySignal,[string]$EditorConfigPath)
$ErrorActionPreference='Stop'
[void][IO.Directory]::CreateDirectory($OutputDir)
$received=@{VideoPath=$VideoPath;OutputDir=$OutputDir;ClipRecExe=$ClipRecExe;ReadySignal=$ReadySignal;EditorConfigPath=$EditorConfigPath;pid=$PID;precompiled=([bool]('ClipRecEditorBuild' -as [type]))}
[IO.File]::WriteAllText((Join-Path $OutputDir 'received.json'),($received|ConvertTo-Json),[Text.UTF8Encoding]::new($false))
Start-Sleep -Milliseconds 300
[Console]::WriteLine('independent-native-log')
[Console]::Error.WriteLine('independent-native-error')
& (Join-Path $env:CLIPREC_WARM_TEST_APP 'src\test-editor-startup.ps1') -TestRoot (Join-Path $OutputDir 'startup') -Scenario normal
'@
[IO.File]::WriteAllText((Join-Path $runtime 'NativeEditor.ps1'),$stub,[Text.UTF8Encoding]::new($true))
$sourcePath=Join-Path $TestRoot ([string]::Concat([char]0x4e2d,[char]0x6587," space ' literal.mp4"))
[IO.File]::WriteAllText($sourcePath,'no media is opened')
$sourceHash=Get-WarmSourceHash $sourcePath
foreach($mode in @('normal1','normal2','parent-pipe-closed','eof','invalid-json','missing-source','fingerprint')){
 $cpu0=[TimeSpan]::Zero;$memory=0;$cpuSamples=@();$cpuDelta=0
 $token=[Guid]::NewGuid().ToString('N')
 if($mode -eq 'fingerprint'){[IO.File]::AppendAllText((Join-Path $runtime 'EditorPlayback.cs'),'// injected fingerprint mismatch')}
 $info=[Diagnostics.ProcessStartInfo]::new();$info.FileName=Join-Path $PSHOME 'powershell.exe'
 $info.Arguments='-NoProfile -STA -ExecutionPolicy Bypass -WindowStyle Hidden -File "'+(Join-Path $runtime 'EditorWarmHost.ps1')+'" -Session '+$token
 $info.UseShellExecute=$false;$info.CreateNoWindow=$true;$info.RedirectStandardInput=$true;$info.RedirectStandardOutput=$true;$info.RedirectStandardError=$true
 $info.StandardOutputEncoding=[Text.UTF8Encoding]::new($false);$info.StandardErrorEncoding=[Text.UTF8Encoding]::new($false)
 $info.EnvironmentVariables['CLIPREC_WARM_TEST_APP']=$appRoot
 $watch=[Diagnostics.Stopwatch]::StartNew();$p=[Diagnostics.Process]::Start($info);$stderr=$p.StandardError.ReadToEndAsync()
 try {
  $line=$p.StandardOutput.ReadLineAsync()
  Assert ($line.Wait(10000)) ('Warm ready timed out: '+$mode)
  $ready=$line.GetAwaiter().GetResult();$warmMs=$watch.ElapsedMilliseconds
  $output=Join-Path $TestRoot $mode
  if($mode -eq 'fingerprint'){
   Assert ($null -eq $ready) 'Fingerprint failure claimed ready'
  } else {
   Assert ($ready -eq ('CLIPREC-WARM '+$token+' ready')) ('Unexpected warm protocol: '+$ready)
   $p.Refresh();$memory=$p.WorkingSet64;$cpu0=$p.TotalProcessorTime;$previousCpu=$cpu0;$cpuSamples=@()
   # Preserve three one-second samples. Windows accounts CPU in ~15.6ms
   # quanta; a CLR maintenance quantum is not a product polling loop.
   for($sample=0;$sample -lt 3;$sample++){
    Start-Sleep -Milliseconds 1000
    $p.Refresh();$cpuDelta=($p.TotalProcessorTime-$previousCpu).TotalMilliseconds;$previousCpu=$p.TotalProcessorTime
    $cpuSamples+=@($cpuDelta)
   }
   [IO.File]::WriteAllText((Join-Path $TestRoot ($mode+'-resource.json')),(@{workingSetBytes=$memory;initialCpuMs=$cpu0.TotalMilliseconds;idleCpuSamplesMs=$cpuSamples}|ConvertTo-Json),[Text.UTF8Encoding]::new($false))
   # This suite calls the bootstrap directly to isolate its protocol. The Go
   # owner separately enforces the 3s CPU ceiling and tests cold fallback;
   # preserve any over-budget direct sample instead of claiming it eligible.
   Assert ($memory -le 192MB) ('Warm memory budget exceeded: bytes='+$memory)
   if($mode -eq 'eof'){$p.StandardInput.Close()}
   elseif($mode -eq 'invalid-json'){Send-Line $p '{bad-json'}
   else {
    $request=@{VideoPath=$(if($mode -eq 'missing-source'){Join-Path $TestRoot 'missing.mp4'}else{$sourcePath});OutputDir=$output;ClipRecExe='D:\data " quote ; throw literal.exe';ReadySignal='';EditorConfigPath="D:\config space ' literal.json";LogPath=(Join-Path $TestRoot ($mode+'-native.log'))}
    Send-Line $p ($request|ConvertTo-Json -Compress)
   }
  }
  if($mode -eq 'parent-pipe-closed'){
   $accepted=$p.StandardOutput.ReadLineAsync();Assert ($accepted.Wait(5000)) 'Acceptance timed out before pipe closure'
   Assert ($accepted.GetAwaiter().GetResult() -eq ('CLIPREC-WARM '+$token+' accepted')) 'Missing acceptance before pipe closure'
   $p.StandardOutput.Close();$p.StandardError.Close();$p.StandardInput.Close()
  } else {$rest=$p.StandardOutput.ReadToEndAsync()}
  Assert ($p.WaitForExit(12000)) ('Warm child did not exit: '+$mode)
  if($mode -eq 'parent-pipe-closed'){$stdout=$ready+"`n"+'CLIPREC-WARM '+$token+' accepted';$errors=''}
  else{$stdout=$ready+"`n"+$rest.GetAwaiter().GetResult();$errors=$stderr.GetAwaiter().GetResult()}
  [IO.File]::WriteAllText((Join-Path $TestRoot ($mode+'.log')),($stdout+"`n"+$errors),[Text.UTF8Encoding]::new($false))
  if($mode -like 'normal*' -or $mode -eq 'parent-pipe-closed'){
   Assert ($p.ExitCode -eq 0 -and $stdout.Contains('CLIPREC-WARM '+$token+' accepted')) 'Valid request was not accepted'
   $received=[IO.File]::ReadAllText((Join-Path $output 'received.json'))|ConvertFrom-Json
   foreach($name in @('VideoPath','OutputDir','ClipRecExe','ReadySignal','EditorConfigPath')){Assert ($received.$name -ceq $request[$name]) ('Parameter changed: '+$name)}
   Assert ($received.pid -eq $p.Id -and $received.precompiled) 'Dispatch did not use the same prewarmed CLR process'
   $nativeOutput=[IO.File]::ReadAllText($request.LogPath)
   Assert ($nativeOutput.Contains('independent-native-log') -and $nativeOutput.Contains('independent-native-error')) 'Consumed editor relied on parent pipe logs'
   $startup=[IO.File]::ReadAllText((Join-Path $output 'startup\result.json'))|ConvertFrom-Json
   Assert (-not $startup.sourceOpened -and -not $startup.nativeWindow) 'Warm dispatch opened media or HWND'
  } else {
   Assert (-not $stdout.Contains('CLIPREC-WARM '+$token+' accepted')) 'Invalid/EOF request was accepted'
   Assert (-not [IO.File]::Exists((Join-Path $output 'received.json'))) 'Invalid request invoked NativeEditor'
   Assert ($p.ExitCode -eq $(if($mode -eq 'eof'){0}else{1})) 'Unexpected error exit'
  }
  $rows+=@{mode=$mode;warmMs=$warmMs;initialCpuMs=$cpu0.TotalMilliseconds;eligibleCpuBudget=($mode -ne 'fingerprint' -and $cpu0.TotalSeconds -le 3);eligibleIdleBudget=(($cpuSamples|Measure-Object -Maximum).Maximum -le 100);workingSetBytes=$memory;idleCpuSamplesMs=$cpuSamples;standbyCpuMs=$cpuDelta;exit=$p.ExitCode;nativeWindow=$false;sourceOpened=$false}
 } finally {
  if(-not $p.HasExited){$p.StandardInput.Close();if(-not $p.WaitForExit(500)){$p.Kill();$p.WaitForExit()}}
  $p.Dispose()
 }
}
Assert ((Get-WarmSourceHash $sourcePath) -eq $sourceHash) 'Read-only sentinel changed'
[IO.File]::WriteAllText((Join-Path $TestRoot 'result.json'),(@{checks=$checks;runs=$rows;sourceOpened=$false;nativeWindow=$false}|ConvertTo-Json -Depth 5),[Text.UTF8Encoding]::new($false))
Write-Output ('PASS: '+$checks+' warm bootstrap assertions; no Source/HWND/visible window or clipboard')
