#!/usr/bin/env python3
"""
Clean up AI-generated verbose comments from Go source files.
Preserves BUG markers and essential documentation.
"""

import os
import re
from pathlib import Path

# Patterns to remove (verbose AI-generated comments)
REMOVAL_PATTERNS = [
    # Remove decorative separator lines
    (r'(?m)^\s*// ═+\s*$\n', ''),
    
    # Remove verbose multi-line function documentation (but keep single line)
    (r'(?s)// \w+(?:Service|Handler|Repository)? (?:implements|handles|returns|moves|is|validates)[^\n]+\n(?:(?!// BUG|func|type|package|const|var)//[^\n]+\n){3,}', ''),
    
    # Remove "Phase X:" or "PHASE X:" headers
    (r'(?m)^\s*// (?:PHASE|Phase) \d+[:.][^\n]*\n', ''),
    
    # Remove "Milestone X:" headers  
    (r'(?m)^\s*// Milestone \d+[:.][^\n]*\n', ''),
    
    # Remove "Step X:" markers
    (r'(?m)^\s*// Step \d+[:.][^\n]*\n', ''),
    
    # Remove verbose section headers
    (r'(?m)^\s*// (?:PURPOSE|FLOW|RESPONSIBILITIES|AUTHENTICATION|REQUEST|SUCCESS RESPONSE|ERROR RESPONSES|CRITICAL|IDEMPOTENCY|SECURITY|LOCKED BALANCE)[:\s][^\n]*\n', ''),
   
    # Remove explanation comment blocks (THIS IS..., WHY THIS..., HOW IT WORKS...)
    (r'(?m)^\s*// (?:THIS IS|WHY THIS|WHY |HOW IT WORKS|HOW |WHAT THIS)[^\n]*\n(?:^\s*//[^\n]*\n)*', ''),
    
    # Remove verbose inline teaching comments
    (r' // (?:This (?:is|prevents|ensures|means|would)|Without this|So |Therefore |Thus )[^\n]*', ''),
    
    # Remove "docs X.X" references
    (r' \(docs \d+\.\d+\)', ''),
    
    # Remove verbose example blocks
    (r'(?m)^\s*// Example[^\n]*\n(?:^\s*//[^\n]*\n)*', ''),
    
    # Remove empty comment lines
    (r'(?m)^\s*//\s*$\n', ''),
    
    # Normalize multiple blank lines to max 2
    (r'\n{3,}', '\n\n'),
]

def should_keep_comment(line):
    """Check if a comment line should be preserved."""
    # Always keep BUG markers
    if 'BUG A1' in line or 'BUG A2' in line or 'BUG D2' in line:
        return True
    # Keep package documentation (first comment in file)
    if line.strip().startswith('// Package '):
        return True
    return False

def clean_file(filepath):
    """Clean verbose comments from a Go file."""
    try:
        with open(filepath, 'r', encoding='utf-8') as f:
            content = f.read()
        
        original_content = content
        
        # Apply all removal patterns
        for pattern, replacement in REMOVAL_PATTERNS:
            content = re.sub(pattern, replacement, content)
        
        # Remove trailing whitespace from lines
        content = '\n'.join(line.rstrip() for line in content.split('\n'))
        
        # Ensure file ends with single newline
        if content and not content.endswith('\n'):
            content += '\n'
        
        # Only write if changed
        if content != original_content:
            with open(filepath, 'w', encoding='utf-8') as f:
                f.write(content)
            return True
        return False
            
    except Exception as e:
        print(f"Error processing {filepath}: {e}")
        return False

def main():
    """Process all Go files in target directories."""
    base_dir = Path(__file__).parent
    target_dirs = [
        base_dir / 'internal' / 'services',
        base_dir / 'internal' / 'repositories',
        base_dir / 'internal' / 'handlers',
        base_dir / 'internal' / 'models',
    ]
    
    files_modified = 0
    files_processed = 0
    
    print("Cleaning up AI-generated comments...\n")
    
    for target_dir in target_dirs:
        if not target_dir.exists():
            print(f"Skipping {target_dir.name} (not found)")
            continue
        
        for go_file in target_dir.rglob('*.go'):
            files_processed += 1
            if clean_file(go_file):
                files_modified += 1
                rel_path = go_file.relative_to(base_dir)
                print(f"✓ Cleaned: {rel_path}")
    
    print(f"\n Summary:")
    print(f"  Files processed: {files_processed}")
    print(f"  Files modified: {files_modified}")
    print(f"  Files unchanged: {files_processed - files_modified}")

if __name__ == '__main__':
    main()
