// Print the text layer of a local PDF with macOS PDFKit, one block per page.
// Use it when the Read tool cannot render a PDF (no poppler installed) or when
// pdf-text.js recovers only part of a file's text.
//
//   swift .claude/skills/add-book-from-pdf/pdf-text.swift <file.pdf> [first] [last]
//
// Pages are 1-based and default to the whole document. Scanned PDFs without
// an OCR layer print nothing for their pages.
import Foundation
import PDFKit

let args = CommandLine.arguments
guard args.count >= 2, let doc = PDFDocument(url: URL(fileURLWithPath: args[1])) else {
    FileHandle.standardError.write("usage: pdf-text.swift <file.pdf> [first] [last]\n".data(using: .utf8)!)
    exit(1)
}
let first = max(1, args.count > 2 ? Int(args[2]) ?? 1 : 1)
let last = min(doc.pageCount, args.count > 3 ? Int(args[3]) ?? doc.pageCount : doc.pageCount)
if first <= last {
    for i in first...last {
        print("===== page \(i)")
        print(doc.page(at: i - 1)?.string ?? "")
    }
}
