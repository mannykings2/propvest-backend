# Simple conversion to RTF format (Word can open this)
$mdFile = "ORBSTACK_MAC_SETUP.md"
$rtfFile = "ORBSTACK_MAC_SETUP.rtf"

# RTF header
$rtf = "{\rtf1\ansi\deff0 "
$rtf += "{\fonttbl{\f0 Calibri;}{\f1 Consolas;}}"
$rtf += "{\colortbl;\red0\green0\blue0;\red47\green79\blue79;}"
$rtf += "\viewkind4\uc1\pard\f0\fs22"

# Read markdown
$content = Get-Content $mdFile

foreach ($line in $content) {
    $line = $line.TrimEnd()
    
    # Skip code block markers
    if ($line -match '^\s*```') {
        continue
    }
    
    # Heading 1
    if ($line -match '^# (.+)$') {
        $rtf += "\par\pard\sb240\sa120\b\fs32 " + $Matches[1] + "\b0\fs22\par"
    }
    # Heading 2
    elseif ($line -match '^## (.+)$') {
        $rtf += "\par\pard\sb180\sa90\b\fs28 " + $Matches[1] + "\b0\fs22\par"
    }
    # Heading 3
    elseif ($line -match '^### (.+)$') {
        $rtf += "\par\pard\sb120\sa60\b\fs24 " + $Matches[1] + "\b0\fs22\par"
    }
    # Bullet point
    elseif ($line -match '^\s*[-\*] (.+)$') {
        $text = $Matches[1] -replace '\*\*(.+?)\*\*', '\b $1\b0'
        $rtf += "\par\pard\li360 \bullet  " + $text
    }
    # Horizontal rule
    elseif ($line -eq '---') {
        $rtf += "\par\pard\brdrb\brdrs\par"
    }
    # Table row
    elseif ($line -match '^\|') {
        # Simple table handling - just output as monospace
        $rtf += "\par\f1\fs18 " + $line + "\f0\fs22"
    }
    # Code or special formatting
    elseif ($line.StartsWith('    ') -or $line.StartsWith("`t")) {
        $text = $line.TrimStart()
        $rtf += "\par\pard\li720\f1\fs18\cf2 " + $text + "\cf1\f0\fs22"
    }
    # Normal paragraph
    elseif ($line.Length -gt 0) {
        # Handle inline bold
        $text = $line -replace '\*\*(.+?)\*\*', '\b $1\b0'
        # Handle inline code
        $text = $text -replace '`(.+?)`', '\f1 $1\f0'
        $rtf += "\par\pard " + $text
    }
    # Empty line
    else {
        $rtf += "\par"
    }
}

# RTF footer
$rtf += "\par}"

# Write RTF file
$rtf | Out-File -FilePath $rtfFile -Encoding ASCII

Write-Host "Created $rtfFile (can be opened in Word)" -ForegroundColor Green
Write-Host "To convert to DOCX: Open in Word, then Save As - Word Document" -ForegroundColor Cyan
