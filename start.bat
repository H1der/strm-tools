@echo off
rem go-alist-strm launcher (Windows)
rem IMPORTANT: SECRET_KEY must match the one used at migration time
set CONFIG_DIR=%~dp0config
set SECRET_KEY=u4y8d03ywp1f0513
set PORT=8080
echo go-alist-strm: http://localhost:8080
"%~dp0server.exe"
pause