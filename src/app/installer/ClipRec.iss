#ifndef FFmpegDir
  #error Define FFmpegDir when building the installer.
#endif
#ifndef FFmpegLicenseDir
  #error Define FFmpegLicenseDir when building the installer.
#endif

[Setup]
AppId={{2BF28817-DB14-4BB6-BCA0-A339C679747D}
AppName=ClipRec 录屏剪辑
AppVersion=0.2.12
AppPublisher=ClipRec
DefaultDirName={localappdata}\Programs\ClipRec
DefaultGroupName=ClipRec 录屏剪辑
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\output
OutputBaseFilename=ClipRec-Setup-0.2.12-x64-essentials
SetupIconFile=..\ClipRec.ico
UninstallDisplayIcon={app}\ClipRec.ico
Compression=lzma2/fast
SolidCompression=yes
WizardStyle=modern
DisableProgramGroupPage=yes
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "其他选项:"; Flags: unchecked

[Files]
Source: "..\build\ClipRec.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\NativeEditor.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\EditorWarmHost.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\EditorLayout.xaml"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\AudioSettings.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\JsonArray.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\ClipModel.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\CropModel.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\ClipRec.Interop.dll"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\ClipRec.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\assets\demo.mp4"; DestDir: "{app}\assets"; Flags: ignoreversion
Source: "{#FFmpegDir}\ffmpeg.exe"; DestDir: "{app}\tools"; Flags: ignoreversion
Source: "{#FFmpegDir}\ffprobe.exe"; DestDir: "{app}\tools"; Flags: ignoreversion
Source: "{#FFmpegLicenseDir}\LICENSE"; DestDir: "{app}\licenses"; DestName: "FFmpeg-LICENSE.txt"; Flags: ignoreversion
Source: "{#FFmpegLicenseDir}\README.txt"; DestDir: "{app}\licenses"; DestName: "FFmpeg-README.txt"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\ClipRec 录屏剪辑"; Filename: "{app}\ClipRec.exe"; WorkingDir: "{app}"; IconFilename: "{app}\ClipRec.ico"
Name: "{autodesktop}\ClipRec 录屏剪辑"; Filename: "{app}\ClipRec.exe"; WorkingDir: "{app}"; IconFilename: "{app}\ClipRec.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\ClipRec.exe"; Description: "启动 ClipRec"; Flags: nowait postinstall skipifsilent

[Messages]
WelcomeLabel1=欢迎安装 ClipRec 录屏剪辑
WelcomeLabel2=安装程序将在此电脑的当前用户目录中安装 ClipRec。%n%n请点击“下一步”继续。
SelectDirLabel3=请选择安装位置，然后点击“下一步”。
ReadyLabel1=安装程序已准备好安装 ClipRec。
FinishedHeadingLabel=ClipRec 安装完成
FinishedLabelNoIcons=ClipRec 已安装完成。
ButtonNext=下一步(&N) >
ButtonBack=< 上一步(&B)
ButtonCancel=取消
ButtonInstall=安装(&I)
ButtonFinish=完成(&F)
ButtonBrowse=浏览(&R)...
