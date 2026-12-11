"""
Convert ORBSTACK_MAC_SETUP.md to DOCX
"""

try:
    from docx import Document
    from docx.shared import Pt, RGBColor, Inches
    from docx.enum.text import WD_PARAGRAPH_ALIGNMENT
except ImportError:
    print("Installing python-docx...")
    import subprocess
    import sys
    subprocess.check_call([sys.executable, "-m", "pip", "install", "python-docx"])
    from docx import Document
    from docx.shared import Pt, RGBColor, Inches
    from docx.enum.text import WD_PARAGRAPH_ALIGNMENT

import re

def parse_markdown_to_docx(md_file, docx_file):
    with open(md_file, 'r', encoding='utf-8') as f:
        lines = f.readlines()
    
    doc = Document()
    
    # Configure normal style
    style = doc.styles['Normal']
    style.font.name = 'Calibri'
    style.font.size = Pt(11)
    
    code_block = False
    code_lines = []
    table_mode = False
    table_lines = []
    
    i = 0
    while i < len(lines):
        line = lines[i].rstrip()
        
        # Code blocks
        if line.startswith('```'):
            if not code_block:
                code_block = True
                code_lines = []
            else:
                # End of code block
                code_block = False
                if code_lines:
                    code_text = '\n'.join(code_lines)
                    p = doc.add_paragraph(code_text)
                    p.runs[0].font.name = 'Consolas'
                    p.runs[0].font.size = Pt(9)
                    p.paragraph_format.left_indent = Inches(0.5)
                    p.paragraph_format.space_before = Pt(6)
                    p.paragraph_format.space_after = Pt(6)
                    # Light gray background
                    shading_elm = p._element.get_or_add_pPr().get_or_add_shd()
                    shading_elm.set('{http://schemas.openxmlformats.org/wordprocessingml/2006/main}fill', 'F0F0F0')
                code_lines = []
            i += 1
            continue
        
        if code_block:
            code_lines.append(line)
            i += 1
            continue
        
        # Tables
        if line.startswith('|'):
            if not table_mode:
                table_mode = True
                table_lines = []
            table_lines.append(line)
            i += 1
            continue
        elif table_mode:
            # Process accumulated table
            table_mode = False
            if len(table_lines) >= 2:
                # Parse table
                rows = []
                for tline in table_lines:
                    if '---' in tline:  # Skip separator row
                        continue
                    cells = [c.strip() for c in tline.split('|')[1:-1]]
                    rows.append(cells)
                
                if rows:
                    table = doc.add_table(rows=len(rows), cols=len(rows[0]))
                    table.style = 'Light Grid Accent 1'
                    for r_idx, row_data in enumerate(rows):
                        for c_idx, cell_data in enumerate(row_data):
                            table.rows[r_idx].cells[c_idx].text = cell_data
            table_lines = []
            # Don't increment i, process this line
            continue
        
        # Headings
        if line.startswith('# '):
            doc.add_heading(line[2:], level=1)
        elif line.startswith('## '):
            doc.add_heading(line[3:], level=2)
        elif line.startswith('### '):
            doc.add_heading(line[4:], level=3)
        elif line.startswith('#### '):
            doc.add_heading(line[5:], level=4)
        
        # Horizontal rule
        elif line.strip() == '---':
            doc.add_paragraph('_' * 50)
        
        # Bullet points
        elif line.startswith('- ') or line.startswith('* '):
            text = line[2:]
            # Handle bold
            text = re.sub(r'\*\*(.*?)\*\*', r'\1', text)
            text = re.sub(r'__(.*?)__', r'\1', text)
            # Handle inline code
            text = re.sub(r'`(.*?)`', r'\1', text)
            doc.add_paragraph(text, style='List Bullet')
        
        # Numbered lists
        elif re.match(r'^\d+\. ', line):
            text = re.sub(r'^\d+\. ', '', line)
            # Handle bold
            text = re.sub(r'\*\*(.*?)\*\*', r'\1', text)
            # Handle inline code
            text = re.sub(r'`(.*?)`', r'\1', text)
            doc.add_paragraph(text, style='List Number')
        
        # Regular paragraph
        elif line.strip():
            # Handle bold
            text = line
            p = doc.add_paragraph()
            
            # Simple handling of bold and inline code
            parts = re.split(r'(\*\*.*?\*\*|`.*?`)', text)
            for part in parts:
                if part.startswith('**') and part.endswith('**'):
                    run = p.add_run(part[2:-2])
                    run.bold = True
                elif part.startswith('`') and part.endswith('`'):
                    run = p.add_run(part[1:-1])
                    run.font.name = 'Consolas'
                    run.font.size = Pt(10)
                else:
                    p.add_run(part)
        
        # Empty line
        else:
            pass  # Skip empty lines for cleaner output
        
        i += 1
    
    doc.save(docx_file)
    print(f"✓ Created {docx_file}")

if __name__ == '__main__':
    parse_markdown_to_docx('ORBSTACK_MAC_SETUP.md', 'ORBSTACK_MAC_SETUP.docx')
