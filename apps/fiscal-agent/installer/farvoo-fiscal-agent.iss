; OULIN Fiscal Agent — Inno Setup (x64). From apps/fiscal-agent:
;   ISCC /DMyAppVersion=0.1.0 installer\farvoo-fiscal-agent.iss
;
; Upgrade story (sole path): elevated Setup → PrepareToInstall taskkill of
; FarvooFiscalAgent.exe then legacy MesaPrintAgent.exe (no AppMutex, no
; CloseApplications yes/no) → overwrite Program Files → optional launch.
; Tray single-instance mutex stays in Go only.

#ifndef MyAppVersion
  #define MyAppVersion "0.1.0"
#endif

#define MyAppName "OULIN Fiscal Agent"
#define MyAppExe "FarvooFiscalAgent.exe"
#define MyAppPublisher "OULIN"
#define MyAppURL "https://github.com/jianping2024/farvoo-fatura"
; Legacy exe name — kill during one-release Mesa → Farvoo migration only.
#define MyLegacyExe "MesaPrintAgent.exe"

[Setup]
; AppId={{GUID}} → Uninstall registry subkey "{GUID}}_is1" (extra "}"). Tray find derives
; keys from fiscalAgentInnoGUID in tray_uninstall_common.go — keep GUID in lockstep.
AppId={{A3B8F2E1-9C4D-4A2B-8E1F-0D5C6B7A8E9F}}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
; Wizard title shows version (AppVerName). ARP / tray uninstall keep stem-only DisplayName.
AppVerName={#MyAppName} {#MyAppVersion}
UninstallDisplayName={#MyAppName}
AppPublisher={#MyAppPublisher}
AppPublisherURL={#MyAppURL}
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
DisableProgramGroupPage=yes
; Admin: match Program Files + HKLM uninstall so Setup detects prior install (overwrite, not "new").
PrivilegesRequired=admin
UsePreviousAppDir=yes
; Do NOT restore prior task checks (default yes). Else upgrading from builds that
; default-checked desktopfiscal still shows it checked despite Flags: unchecked.
UsePreviousTasks=no
; No AppMutex (that blocks with "please close then OK/Cancel"). No CloseApplications
; (that asks yes/no to close). PrepareToInstall kills the tray quietly before file copy.
CloseApplications=no
RestartApplications=no
OutputDir=..\dist
OutputBaseFilename=FarvooFiscalAgent-Setup-amd64
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ShowLanguageDialog=yes
; Sole EULA text: installer/LICENSE.txt (Agent + Client share; require accept to continue).
LicenseFile=LICENSE.txt
InfoBeforeFile=wizard-before.txt
InfoAfterFile=wizard-after.txt
; Setup package only: a downloaded Setup on the desktop must not look like the Agent.
SetupIconFile=..\assets\agent_setup_icon.ico
UninstallDisplayIcon={app}\{#MyAppExe}

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "chinesesimplified"; MessagesFile: "languages\ChineseSimplified.isl"
Name: "portuguese"; MessagesFile: "compiler:Languages\Portuguese.isl"

[Tasks]
Name: "desktopicon"; Description: "Create an OULIN Fiscal Agent shortcut on the desktop"; GroupDescription: "Desktop shortcut:"; Flags: unchecked
Name: "desktopfiscal"; Description: "Create an OULIN Fiscal (WebView2) shortcut on the desktop"; GroupDescription: "Desktop shortcut:"; Flags: unchecked
Name: "autostart"; Description: "Start OULIN Fiscal Agent when you sign in to Windows"; GroupDescription: "Sign-in startup:"; Flags: unchecked
Name: "webview2"; Description: "Install Microsoft Edge WebView2 Runtime if missing (recommended for fiscal UI)"; GroupDescription: "Prerequisites:"

[Files]
Source: "..\dist\amd64\{#MyAppExe}"; DestDir: "{app}"; Flags: ignoreversion restartreplace
Source: "..\dist\amd64\VERSION.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "WINDOWS-README.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\assets\fiscal_app_icon.ico"; DestDir: "{app}"; Flags: ignoreversion
; AT test pack materials (public TesteWebservices; Agent seeds fiscal_at_env=test when empty).
Source: "..\internal\fiscal\at\testdata\transport\certificados\current\TesteWebservices.pfx"; DestDir: "{app}\at-certs"; DestName: "TesteWebservices.pfx"; Flags: ignoreversion
Source: "..\internal\fiscal\at\testdata\transport\certificados\current\ChavePublicaAT.cer"; DestDir: "{app}\at-certs"; DestName: "ChavePublicaAT.cer"; Flags: ignoreversion
Source: "deps\MicrosoftEdgeWebview2Setup.exe"; DestDir: "{tmp}"; Flags: deleteafterinstall; Tasks: webview2

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExe}"
Name: "{group}\OULIN 开票"; Filename: "{app}\{#MyAppExe}"; Parameters: "fiscal"; IconFilename: "{app}\fiscal_app_icon.ico"
Name: "{group}\Printer settings"; Filename: "{app}\{#MyAppExe}"; Parameters: "configure"
Name: "{group}\Read me"; Filename: "{app}\WINDOWS-README.txt"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExe}"; Tasks: desktopicon
Name: "{autodesktop}\OULIN 开票"; Filename: "{app}\{#MyAppExe}"; Parameters: "fiscal"; IconFilename: "{app}\fiscal_app_icon.ico"; Tasks: desktopfiscal
Name: "{userstartup}\{#MyAppName}"; Filename: "{app}\{#MyAppExe}"; Tasks: autostart

[Run]
Filename: "{tmp}\MicrosoftEdgeWebview2Setup.exe"; Parameters: "/silent /install"; StatusMsg: "Installing WebView2 Runtime..."; Tasks: webview2; Check: NeedsWebView2; Flags: waituntilterminated
Filename: "{app}\{#MyAppExe}"; Parameters: "--ui-locale={code:SelectedUILocale}"; Description: "Launch OULIN Fiscal Agent now"; Flags: nowait postinstall skipifsilent

[Code]
function SelectedUILocale(Param: String): String;
begin
  case ActiveLanguage of
    'chinesesimplified': Result := 'zh';
    'portuguese': Result := 'pt';
  else
    Result := 'en';
  end;
end;

function NeedsWebView2: Boolean;
begin
  Result := not RegKeyExists(HKLM, 'SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}');
  if Result then
    Result := not RegKeyExists(HKLM, 'SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}');
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  { Quiet stop so Program Files exe can be replaced; ignore non-zero if not running. }
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM {#MyAppExe} /T', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  { Migration window: also stop legacy Mesa Print Agent process name. }
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM {#MyLegacyExe} /T', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Result := '';
end;
