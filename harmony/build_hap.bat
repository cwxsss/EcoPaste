@echo off
setlocal enabledelayedexpansion

echo ===================================================
echo   EcoPaste HarmonyOS HAP Build Tool
echo ===================================================

set "DEVECO_DIR="
if defined DEVECO_HOME if exist "%DEVECO_HOME%\tools\hvigor\bin\hvigorw.bat" set "DEVECO_DIR=%DEVECO_HOME%"
if not defined DEVECO_DIR if defined DEVECO_SDK_HOME for %%D in ("%DEVECO_SDK_HOME%\..") do if exist "%%~fD\tools\hvigor\bin\hvigorw.bat" set "DEVECO_DIR=%%~fD"
if not defined DEVECO_DIR for /d %%D in ("D:\DevEco\DevEco Studio*" "E:\DevEnv\deveco-sdk\DevEco*" "E:\software\DevEco Studio*") do if not defined DEVECO_DIR if exist "%%~fD\tools\hvigor\bin\hvigorw.bat" set "DEVECO_DIR=%%~fD"
if not defined DEVECO_DIR (
    echo [ERROR] DevEco Studio not found. Set DEVECO_HOME to its installation directory.
    pause
    exit /b 1
)

set "JAVA_HOME=%DEVECO_DIR%\jbr"
set "NODE_HOME=%DEVECO_DIR%\tools\node"
set "DEVECO_SDK_HOME=%DEVECO_DIR%\sdk"
set "PATH=%DEVECO_DIR%\jbr\bin;%DEVECO_DIR%\tools\node;%PATH%"

set "SRC_DIR=%~dp0"
set "BUILD_DIR=D:\EcoPaste_Harmony_Project\build-%RANDOM%-%RANDOM%"

set "DO_BUMP=1"
for %%a in (%*) do (
    if /i "%%~a"=="--no-bump" set "DO_BUMP=0"
)

if "%DO_BUMP%"=="1" (
    echo [1/5] Auto-incrementing HarmonyOS version...
    call node "%SRC_DIR%bump_version.cjs" %*
) else (
    echo [1/5] Skipping version bump (--no-bump^)
)

for /f "delims=" %%v in ('node "%SRC_DIR%bump_version.cjs" --get') do set "APP_VERSION=%%v"
for /f "delims=" %%c in ('node "%SRC_DIR%bump_version.cjs" --get-code') do set "APP_CODE=%%c"

echo Target Version: v%APP_VERSION% (versionCode: %APP_CODE%)

echo.
echo [2/5] Syncing source files to ASCII workspace: %BUILD_DIR% ...
if exist "%BUILD_DIR%" exit /b 1
robocopy "%SRC_DIR:~0,-1%" "%BUILD_DIR%" /E /XD .hvigor build /XF *.log *.hap *.app build_hap.bat local.properties >nul
if errorlevel 8 exit /b 1

if not exist "%BUILD_DIR%\local.properties" (
    echo sdk.dir=%DEVECO_SDK_HOME:\=/% > "%BUILD_DIR%\local.properties"
)

cd /d "%BUILD_DIR%"

echo.
echo [3/5] Building Debug HAP...
call "%DEVECO_DIR%\tools\hvigor\bin\hvigorw.bat" assembleApp --mode project -p product=default -p buildMode=debug --no-daemon
if errorlevel 1 (
    echo [ERROR] Debug build failed!
    cd /d "%SRC_DIR%"
    exit /b 1
)

set "DEBUG_HAP="
if exist "%BUILD_DIR%\entry\build\default\outputs\default\app\entry-default.hap" set "DEBUG_HAP=%BUILD_DIR%\entry\build\default\outputs\default\app\entry-default.hap"
if not defined DEBUG_HAP if exist "%BUILD_DIR%\entry\build\default\outputs\default\entry-default-unsigned.hap" set "DEBUG_HAP=%BUILD_DIR%\entry\build\default\outputs\default\entry-default-unsigned.hap"
if defined DEBUG_HAP (
    copy /y "%DEBUG_HAP%" "%SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%-debug.hap" >nul
    echo [SUCCESS] Debug HAP generated: %SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%-debug.hap
 ) else (
    echo [ERROR] Debug HAP was not found under %BUILD_DIR%\entry\build\default\outputs\default
    cd /d "%SRC_DIR%"
    exit /b 1
)

echo.
echo [4/5] Building Release HAP...
call "%DEVECO_DIR%\tools\hvigor\bin\hvigorw.bat" assembleApp --mode project -p product=default -p buildMode=release --no-daemon
if errorlevel 1 (
    echo [ERROR] Release build failed!
    cd /d "%SRC_DIR%"
    exit /b 1
)

set "RELEASE_HAP="
if exist "%BUILD_DIR%\entry\build\default\outputs\default\app\entry-default.hap" set "RELEASE_HAP=%BUILD_DIR%\entry\build\default\outputs\default\app\entry-default.hap"
if not defined RELEASE_HAP if exist "%BUILD_DIR%\entry\build\default\outputs\default\entry-default-unsigned.hap" set "RELEASE_HAP=%BUILD_DIR%\entry\build\default\outputs\default\entry-default-unsigned.hap"
if defined RELEASE_HAP (
    copy /y "%RELEASE_HAP%" "%SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%-release.hap" >nul
    copy /y "%RELEASE_HAP%" "%SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%.hap" >nul
    copy /y "%RELEASE_HAP%" "%SRC_DIR%EcoPaste-HarmonyOS-latest.hap" >nul
    echo [SUCCESS] Release HAP generated: %SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%-release.hap
    echo [SUCCESS] Default HAP generated: %SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%.hap
    echo [SUCCESS] Latest HAP link updated: %SRC_DIR%EcoPaste-HarmonyOS-latest.hap
 ) else (
    echo [ERROR] Release HAP was not found under %BUILD_DIR%\entry\build\default\outputs\default
    cd /d "%SRC_DIR%"
    exit /b 1
)

set "APP_PATH="
for %%F in ("%BUILD_DIR%\build\outputs\default\*.app") do if not defined APP_PATH if exist "%%~fF" set "APP_PATH=%%~fF"
if defined APP_PATH (
    copy /y "%APP_PATH%" "%SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%.app" >nul
    echo [SUCCESS] Release APP generated: %SRC_DIR%EcoPaste-HarmonyOS-v%APP_VERSION%.app
)

echo.
echo [5/5] Done! All generated files in %SRC_DIR%:
dir /b "%SRC_DIR%*.hap" "%SRC_DIR%*.app" 2>nul

cd /d "%SRC_DIR%"
