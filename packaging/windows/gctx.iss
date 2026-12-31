; Build: ISCC /DVersion=1.0.0 /DArch=amd64 /DSource=<folder with gctx.exe> gctx.iss
[Setup]
AppId={{8E2A6C1D-4B7F-4E0B-9C3A-5D7E1F2A9B44}
AppName=gctx
AppVersion={#Version}
AppPublisher=Daniel F Yepes O
AppPublisherURL=https://github.com/danielfyo/GitContext
DefaultDirName={autopf}\gctx
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog commandline
LicenseFile=..\..\LICENSE
OutputDir=..\..\dist
OutputBaseFilename=gctx_windows_{#Arch}_setup
ChangesEnvironment=yes
#if Arch == "arm64"
ArchitecturesAllowed=arm64
ArchitecturesInstallIn64BitMode=arm64
#else
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#endif

[Files]
Source: "{#Source}\gctx.exe"; DestDir: "{app}"; Flags: ignoreversion

[Code]
function EnvRoot: Integer;
begin
  if IsAdminInstallMode then Result := HKEY_LOCAL_MACHINE else Result := HKEY_CURRENT_USER;
end;

function EnvKey: String;
begin
  if IsAdminInstallMode then
    Result := 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
  else
    Result := 'Environment';
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  Path: String;
begin
  if CurStep <> ssPostInstall then exit;
  if not RegQueryStringValue(EnvRoot, EnvKey, 'Path', Path) then Path := '';
  if Pos(';' + Lowercase(ExpandConstant('{app}')) + ';', ';' + Lowercase(Path) + ';') > 0 then exit;
  if (Path <> '') and (Path[Length(Path)] <> ';') then Path := Path + ';';
  RegWriteExpandStringValue(EnvRoot, EnvKey, 'Path', Path + ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Path, Entry: String;
  Index: Integer;
begin
  if CurUninstallStep <> usPostUninstall then exit;
  if not RegQueryStringValue(EnvRoot, EnvKey, 'Path', Path) then exit;
  Path := ';' + Path + ';';
  Entry := ';' + Lowercase(ExpandConstant('{app}')) + ';';
  Index := Pos(Entry, Lowercase(Path));
  if Index = 0 then exit;
  Delete(Path, Index, Length(Entry) - 1);
  RegWriteExpandStringValue(EnvRoot, EnvKey, 'Path', Copy(Path, 2, Length(Path) - 2));
end;
