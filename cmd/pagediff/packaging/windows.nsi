Unicode true
!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!include "MUI2.nsh"
Name "PageDiff"
OutFile "${OUTPUT}"
InstallDir "$LOCALAPPDATA\Programs\PageDiff"
InstallDirRegKey HKCU "Software\zc310\PageDiff" "InstallDir"
RequestExecutionLevel user
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

Section "PageDiff"
  SetOutPath "$INSTDIR"
  File /oname=pagediff.exe "${BINARY}"
  File /oname=icon.ico "${ICON}"
  File /oname=README.md "${ROOT}/cmd/pagediff/README.md"
  File "${ROOT}/LICENSE"
  File "${ROOT}/NOTICE"
  File "${ROOT}/THIRD-PARTY-LICENSES"
  File /oname=ADOBE-GB1-NOTICE "${ROOT}/internal/cidmap/NOTICE"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKCU "Software\zc310\PageDiff" "InstallDir" "$INSTDIR"
  CreateShortcut "$SMPROGRAMS\PageDiff.lnk" "$INSTDIR\pagediff.exe" "" "$INSTDIR\icon.ico"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\PageDiff" "DisplayName" "PageDiff"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\PageDiff" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\PageDiff" "DisplayIcon" '$\"$INSTDIR\icon.ico$\",0'
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\PageDiff" "UninstallString" '$\"$INSTDIR\Uninstall.exe$\"'
SectionEnd

Section "Uninstall"
  ReadRegStr $0 HKCU "Software\zc310\PageDiff" "InstallDir"
  StrCmp $0 "$INSTDIR" 0 skip_registry_cleanup
  Delete "$SMPROGRAMS\PageDiff.lnk"
  DeleteRegKey HKCU "Software\zc310\PageDiff"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\PageDiff"
skip_registry_cleanup:
  Delete "$INSTDIR\pagediff.exe"
  Delete "$INSTDIR\icon.ico"
  Delete "$INSTDIR\README.md"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\THIRD-PARTY-LICENSES"
  Delete "$INSTDIR\ADOBE-GB1-NOTICE"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
