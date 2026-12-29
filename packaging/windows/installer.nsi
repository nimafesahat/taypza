Unicode true
!include "MUI2.nsh"

!define APP_NAME "Taypza"
!ifndef APP_VERSION
!define APP_VERSION "0.1.0"
!endif
!define APP_PUBLISHER "Taypza"
!define APP_EXE "taypza.exe"
!define APP_UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Taypza"

Name "${APP_NAME} ${APP_VERSION}"
Caption "${APP_NAME} Setup"
OutFile "bin\release\Taypza-Setup-${APP_VERSION}-win-x64.exe"
InstallDir "$LOCALAPPDATA\Programs\Taypza"
InstallDirRegKey HKCU "Software\Taypza" "InstallDir"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ShowInstDetails show
ShowUnInstDetails show

!define MUI_ABORTWARNING
!define MUI_ICON "assets\branding\taypza.ico"
!define MUI_UNICON "assets\branding\taypza.ico"
!define MUI_WELCOMEPAGE_TITLE "Install Taypza"
!define MUI_WELCOMEPAGE_TEXT "Install Taypza, the private offline voice-typing widget. Your settings and speech models are kept in your user profile."
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!define MUI_FINISHPAGE_RUN_TEXT "Launch Taypza now"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "LICENSE"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "Taypza application" SEC_APP
  SectionIn RO
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  File "bin\taypza.exe"
  File "packaging\windows\README-models.txt"
  File "LICENSE"

  ; The installer ships Microsoft's official Evergreen WebView2 bootstrapper.
  File "packaging\windows\webview2\MicrosoftEdgeWebview2Setup.exe"

  CreateDirectory "$APPDATA\Taypza\models"
  CreateDirectory "$SMPROGRAMS\Taypza"
  CreateShortcut "$SMPROGRAMS\Taypza\Taypza.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateShortcut "$DESKTOP\Taypza.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateShortcut "$SMPROGRAMS\Taypza\Model setup.lnk" "$INSTDIR\README-models.txt"

  WriteRegStr HKCU "Software\Taypza" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "DisplayName" "Taypza"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "Publisher" "${APP_PUBLISHER}"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${APP_UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${APP_UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${APP_UNINSTALL_KEY}" "NoRepair" 1
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; Install or update the Evergreen WebView2 Runtime. Do not fail the app
  ; installation if Microsoft temporarily returns a non-zero installer code.
  ExecWait '"$INSTDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install' $0
  Delete "$INSTDIR\MicrosoftEdgeWebview2Setup.exe"
SectionEnd

Section "Uninstall"
  SetShellVarContext current
  Delete "$DESKTOP\Taypza.lnk"
  Delete "$SMPROGRAMS\Taypza\Taypza.lnk"
  Delete "$SMPROGRAMS\Taypza\Model setup.lnk"
  RMDir "$SMPROGRAMS\Taypza"
  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\README-models.txt"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${APP_UNINSTALL_KEY}"
  DeleteRegKey HKCU "Software\Taypza"
  ; Deliberately preserve %APPDATA%\Taypza (settings and downloaded models).
SectionEnd
