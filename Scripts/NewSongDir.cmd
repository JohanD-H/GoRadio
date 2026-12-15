@echo off
pushd c:\RadioDJ
if "%~1" EQU "christmas" goto christmas
if "%~1" EQU "normal" goto normal

:christmas
if exist settings_general.xml (
   if exist settings-general-backup.xml (
      del /Q settings-general-backup.xml > :nul
   )
   ren settings_general.xml settings_general-backup.xml
   if exist settings_general-christmas.xml (
      copy /V /Y settings_general-christmas.xml settings_general.xml
   )
)
goto exit

:normal
if exist settings_general.xml (
   if exist settings-general-backup.xml (
      del /Q settings-general-backup.xml > :nul
   )
   ren settings_general.xml settings_general-backup.xml
   if exist settings_general-normal.xml (
      copy /V /Y settings_general-normal.xml settings_general.xml
   )
)
goto exit

:exit
popd