# Convert Markdown to DOCX using Word COM automation
$mdFile = "TASK-A1-RECORDING-SCRIPT-WINDOWS-UPDATED.md"
$docxFile = "TASK-A1-RECORDING-SCRIPT-WINDOWS-UPDATED.docx"

# Read markdown content
$content = Get-Content $mdFile -Raw

try {
    # Create Word application
    $word = New-Object -ComObject Word.Application
    $word.Visible = $false
    
    # Create new document
    $doc = $word.Documents.Add()
    $selection = $word.Selection
    
    # Insert content
    $selection.TypeText($content)
    
    # Save as DOCX
    $fullPath = Join-Path $PSScriptRoot $docxFile
    $doc.SaveAs([ref]$fullPath, [ref]16) # 16 = wdFormatDocumentDefault
    
    # Close
    $doc.Close()
    $word.Quit()
    
    Write-Host "✓ Created: $docxFile" -ForegroundColor Green
    
} catch {
    Write-Host "Error: $($_.Exception.Message)" -ForegroundColor Red
} finally {
    # Clean up COM objects
    if ($doc) { [System.Runtime.Interopservices.Marshal]::ReleaseComObject($doc) | Out-Null }
    if ($word) { [System.Runtime.Interopservices.Marshal]::ReleaseComObject($word) | Out-Null }
    [System.GC]::Collect()
    [System.GC]::WaitForPendingFinalizers()
}
