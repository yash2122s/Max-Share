Unicode true
!include "MUI2.nsh"
Name "MAX Share"
OutFile "../dist/MAX-Share-Setup.exe"
InstallDir "$LOCALAPPDATA\Programs\MAX Share"
RequestExecutionLevel user
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
Section
 SetOutPath "$INSTDIR"
 File "../dist/MAX-Share-Windows.exe"
 WriteUninstaller "$INSTDIR\Uninstall.exe"
 CreateShortcut "$SMPROGRAMS\MAX Share.lnk" "$INSTDIR\MAX-Share-Windows.exe"
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\MAXShare" "DisplayName" "MAX Share"
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\MAXShare" "UninstallString" '"$INSTDIR\Uninstall.exe"'
 WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\MAXShare" "DisplayVersion" "5.0.5"
SectionEnd
Section "Uninstall"
 Delete "$SMPROGRAMS\MAX Share.lnk"
 Delete "$INSTDIR\MAX-Share-Windows.exe"
 Delete "$INSTDIR\Uninstall.exe"
 RMDir "$INSTDIR"
 DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\MAXShare"
SectionEnd
