# Script to clean up AI-generated verbose comments from Go files
# Preserves BUG markers (BUG A1, BUG A2, BUG D2) and essential package documentation

param(
    [string]$Path = ".",
    [switch]$DryRun
)

$filesModified = 0
$totalRemovals = 0

function Remove-VerboseComments {
    param([string]$FilePath)
    
    $content = Get-Content $FilePath -Raw
    $originalContent = $content
    $removals = 0
    
    # Patterns to remove (AI slop markers)
    $patterns = @(
        # Remove decorative separators
        '(?m)^\s*// ═+\s*$\n',
        # Remove "PHASE X:" or "Phase X:" headers
        '(?m)^\s*// (?:PHASE|Phase) \d+:.*$\n',
        # Remove "Milestone X:" headers
        '(?m)^\s*// Milestone \d+:.*$\n',
        # Remove "docs 2.3" references
        ' \(docs \d+\.\d+\)',
        # Remove verbose multi-line block comments before functions (but keep BUG markers)
        '(?s)(?<!//)// \w+ (?:handles|returns|implements|moves|resolves)[^\n]+\n(?:(?!// BUG|func|type|package|import|var|const)//[^\n]+\n)+',
        # Remove "Step N:" markers
        '(?m)^\s*// Step \d+:.*$\n',
        # Remove "FLOW:" sections
        '(?m)^\s*// FLOW:\s*$\n(?:^\s*//[^\n]*\n)*',
        # Remove "PURPOSE:" sections
        '(?m)^\s*// PURPOSE:\s*$\n(?:^\s*//[^\n]*\n)*',
        # Remove "RESPONSIBILITIES:" sections
        '(?m)^\s*// RESPONSIBILITIES:\s*$\n(?:^\s*//[^\n]*\n)*',
        # Remove "CRITICAL:" warning blocks
        '(?m)^\s*// CRITICAL:[^\n]*\n(?:^\s*//[^\n]*\n)*',
        # Remove "WHY" explanation blocks
        '(?m)^\s*// WHY [^:]+:\s*$\n(?:^\s*//[^\n]*\n)*',
        # Remove "HOW" explanation blocks
        '(?m)^\s*// HOW [^:]+:\s*$\n(?:^\s*//[^\n]*\n)*',
        # Remove "EXAMPLE:" blocks  
        '(?m)^\s*// EXAMPLE[^\n]*\n(?:^\s*//[^\n]*\n)*',
        # Remove "NOTE:" single-line verbose notes (but keep short ones)
        '(?m)^\s*// NOTE: (?!wallet_transactions)[^\n]{80,}\n',
        # Remove educational inline comments
        ' // (?:This (?:is|prevents|ensures|means)|Without this)',
        # Remove pattern explanation comments
        ' // (?:So|Therefore|Thus|Hence)',
        # Clean up triple newlines to double
        '\n\n\n+',
        '\n\n'
    )
    
    foreach ($pattern in $patterns) {
        $newContent = $content -replace $pattern, ''
        if ($newContent -ne $content) {
            $removals++
            $content = $newContent
        }
    }
    
    # Remove empty comment blocks (lines with just //)
    $content = $content -replace '(?m)^\s*//\s*$\n', ''
    
    # Normalize whitespace - max 2 consecutive blank lines
    $content = $content -replace '\n{3,}', "`n`n"
    
    return @{
        Content = $content
        Modified = ($content -ne $originalContent)
        Removals = $removals
    }
}

Write-Host "Cleaning up AI-generated comments..." -ForegroundColor Cyan
Write-Host "Target directories: internal/services, internal/repositories, internal/handlers, internal/models" -ForegroundColor Cyan
Write-Host ""

$directories = @("internal/services", "internal/repositories", "internal/handlers", "internal/models")

foreach ($dir in $directories) {
    $dirPath = Join-Path $Path $dir
    if (-not (Test-Path $dirPath)) {
        Write-Host "Skipping $dir (not found)" -ForegroundColor Yellow
        continue
    }
    
    $files = Get-ChildItem -Path $dirPath -Filter *.go -Recurse -File
    
    foreach ($file in $files) {
        $result = Remove-VerboseComments -FilePath $file.FullName
        
        if ($result.Modified) {
            if ($DryRun) {
                Write-Host "[DRY RUN] Would modify: $($file.Name)" -ForegroundColor Yellow
            } else {
                Set-Content -Path $file.FullName -Value $result.Content -NoNewline
                Write-Host "✓ Cleaned: $($file.Name)" -ForegroundColor Green
            }
            $filesModified++
            $totalRemovals += $result.Removals
        }
    }
}

Write-Host ""
Write-Host "Summary:" -ForegroundColor Cyan
Write-Host "  Files modified: $filesModified" -ForegroundColor White
Write-Host "  Pattern removals: $totalRemovals" -ForegroundColor White

if ($DryRun) {
    Write-Host ""
    Write-Host "This was a DRY RUN. No files were actually modified." -ForegroundColor Yellow
    Write-Host "Run without -DryRun flag to apply changes." -ForegroundColor Yellow
}
