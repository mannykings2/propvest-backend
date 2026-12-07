# Starts the local dev PostgreSQL 18 instance with a clean PATH.
#
# Launching pg_ctl from Git Bash gives the postgres child processes a PATH that
# contains MSYS/MinGW DLLs (libintl, libiconv, zlib). PostgreSQL's backend then
# dies at startup with 0xC0000142 (DLL initialization failed) and the server
# logs "client backend was terminated by exception". Limiting PATH to the
# PostgreSQL bin directory plus System32 avoids that entirely.
$ErrorActionPreference = 'Stop'

$pgBin = 'C:\Program Files\PostgreSQL\18\bin'
$dataDir = 'C:\Users\USER\pgdata18'
$logFile = 'C:\Users\USER\AppData\Local\Temp\pg18_dev.log'

$env:Path = "$pgBin;C:\Windows\system32;C:\Windows;C:\Windows\System32\Wbem"

& "$pgBin\pg_ctl.exe" -D $dataDir -l $logFile -w -t 60 start
exit $LASTEXITCODE
