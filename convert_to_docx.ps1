# Convert ORBSTACK_MAC_SETUP.md to DOCX using Word COM automation

$mdFile = "ORBSTACK_MAC_SETUP.md"
$docxFile = "ORBSTACK_MAC_SETUP.docx"

try {
    # Create Word application
    $word = New-Object -ComObject Word.Application
    $word.Visible = $false
    
    # Create new document
    $doc = $word.Documents.Add()
    
    # Read markdown file
    $content = Get-Content $mdFile -Raw
    
    # Simple conversion: add content as text
    # Word will preserve most formatting
    $selection = $word.Selection
    
    # Split content by lines
    $lines = $content -split "`n"
    
    foreach ($line in $lines) {
        $line = $line.Trim()
        
        if ($line -match '^# (.+)$') {
            # Heading 1
            $selection.Style = "Heading 1"
            $selection.TypeText($Matches[1])
            $selection.TypeParagraph()
        }
        elseif ($line -match '^## (.+)$') {
            # Heading 2
            $selection.Style = "Heading 2"
            $selection.TypeText($Matches[1])
            $selection.TypeParagraph()
        }
        elseif ($line -match '^### (.+)$') {
            # Heading 3
            $selection.Style = "Heading 3"
            $selection.TypeText($Matches[1])
            $selection.TypeParagraph()
        }
        elseif ($line -match '^\s*```') {
            # Code block marker - skip
            continue
        }
        elseif ($line -match '^\s*[-\*] (.+)$') {
            # Bullet point
            $selection.Style = "Normal"
            $selection.TypeText("• " + $Matches[1])
            $selection.TypeParagraph()
        }
        elseif ($line -eq '---') {
            # Horizontal rule
            $selection.TypeText("_" * 50)
            $selection.TypeParagraph()
        }
        elseif ($line.Length -gt 0) {
            # Normal text
            $selection.Style = "Normal"
            $selection.TypeText($line)
            $selection.TypeParagraph()
        }
        else {
            # Empty line
            $selection.TypeParagraph()
        }
    }
    
    # Save as DOCX
    $fullPath = Join-Path (Get-Location) $docxFile
    $doc.SaveAs($fullPath, 16)  # 16 = wdFormatDocumentDefault (docx)
    
    Write-Host "✓ Created $docxFile" -ForegroundColor Green
    
    # Clean up
    $doc.Close()
    $word.Quit()
    [System.Runtime.Interopservices.Marshal]::ReleaseComObject($word) | Out-Null
    Remove-Variable word
}
catch {
    Write-Host "Error: $_" -ForegroundColor Red
    Write-Host "Word may not be installed or COM automation may not be available." -ForegroundColor Yellow
    
    # Fallback: Just copy the markdown file
    Copy-Item $mdFile "ORBSTACK_MAC_SETUP.txt"
    Write-Host "✓ Created ORBSTACK_MAC_SETUP.txt as fallback" -ForegroundColor Yellow
}
finally {
    # Ensure Word is closed
    if ($word) {
        try { $word.Quit() } catch {}
    }
}
