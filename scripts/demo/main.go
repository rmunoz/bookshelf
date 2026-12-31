// Command demo fills a throwaway library with public books and made-up usage,
// for the screenshots in the README. Run scripts/demo/screenshots.sh.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"
	"uuid"

	"github.com/rmunoz/bookshelf/internal/catalog"
	"github.com/rmunoz/bookshelf/internal/store"
)

func main() {
	path := flag.String("db", "", "new database to fill (required)")
	flag.Parse()
	if *path == "" {
		log.Fatal("-db is required: never point it at a real catalog")
	}
	if err := run(context.Background(), *path); err != nil {
		log.Fatal(err)
	}
}

type demoBook struct {
	title, author, publisher string
	year                     int
	area, topics             string
	level                    catalog.Level
	// chapters are titles separated by "|", each about 30 pages long.
	chapters string
}

var books = []demoBook{
	{"Designing Data-Intensive Applications", "Martin Kleppmann", "O'Reilly", 2017, "computer-science", "databases,distributed-systems", "intermediate",
		"Reliable, Scalable, and Maintainable Applications|Data Models and Query Languages|Storage and Retrieval|Encoding and Evolution|Replication|Partitioning|Transactions|The Trouble with Distributed Systems|Consistency and Consensus|Batch Processing|Stream Processing|The Future of Data Systems"},
	{"Operating Systems: Three Easy Pieces", "Remzi Arpaci-Dusseau", "Arpaci-Dusseau Books", 2018, "computer-science", "operating-systems", "introductory",
		"Processes|Scheduling|Address Spaces|Paging|Threads and Locks|Condition Variables|Hard Disk Drives|File System Implementation|Crash Consistency: FSCK and Journaling|Log-structured File Systems|Distributed Systems"},
	{"Structure and Interpretation of Computer Programs", "Harold Abelson", "MIT Press", 1996, "computer-science", "programming-languages", "intermediate",
		"Building Abstractions with Procedures|Building Abstractions with Data|Modularity, Objects, and State|Metalinguistic Abstraction|Computing with Register Machines"},
	{"Crafting Interpreters", "Robert Nystrom", "Genever Benning", 2021, "computer-science", "programming-languages,compilers", "introductory",
		"Scanning|Representing Code|Parsing Expressions|Evaluating Expressions|Functions|Classes|A Virtual Machine|Garbage Collection"},
	{"Introduction to Algorithms", "Thomas H. Cormen", "MIT Press", 2022, "computer-science", "algorithms", "intermediate",
		"The Role of Algorithms in Computing|Getting Started|Divide-and-Conquer|Sorting and Order Statistics|Data Structures|Dynamic Programming|Greedy Algorithms|B-Trees|Graph Algorithms|NP-Completeness"},
	{"The Go Programming Language", "Alan A. A. Donovan", "Addison-Wesley", 2015, "computer-science", "programming-languages", "introductory",
		"Tutorial|Program Structure|Basic Data Types|Composite Types|Functions|Methods|Interfaces|Goroutines and Channels|Testing"},
	{"Computer Networking: A Top-Down Approach", "James Kurose", "Pearson", 2021, "computer-science", "networking", "introductory",
		"Computer Networks and the Internet|Application Layer|Transport Layer|The Network Layer: Data Plane|The Network Layer: Control Plane|The Link Layer"},
	{"Compilers: Principles, Techniques, and Tools", "Alfred V. Aho", "Addison-Wesley", 2006, "computer-science", "compilers", "advanced",
		"Introduction|Lexical Analysis|Syntax Analysis|Syntax-Directed Translation|Intermediate-Code Generation|Run-Time Environments|Code Generation"},
	{"The Pragmatic Programmer", "David Thomas", "Addison-Wesley", 2019, "computer-science", "software-engineering", "introductory",
		"A Pragmatic Philosophy|A Pragmatic Approach|The Basic Tools|Pragmatic Paranoia|Bend, or Break|Concurrency"},
	{"Database System Concepts", "Abraham Silberschatz", "McGraw-Hill", 2019, "computer-science", "databases", "intermediate",
		"Relational Model|SQL|Database Design|Storage and File Structures|Indexing|Query Processing|Query Optimization|Transactions|Concurrency Control|Recovery System"},
	{"Linear Algebra Done Right", "Sheldon Axler", "Springer", 2024, "mathematics", "linear-algebra", "intermediate",
		"Vector Spaces|Finite-Dimensional Vector Spaces|Linear Maps|Polynomials|Eigenvalues and Eigenvectors|Inner Product Spaces|Operators on Inner Product Spaces"},
	{"How to Prove It", "Daniel J. Velleman", "Cambridge University Press", 2019, "mathematics", "proofs", "introductory",
		"Sentential Logic|Quantificational Logic|Proofs|Relations|Functions|Mathematical Induction|Number Theory|Infinite Sets"},
	{"Concrete Mathematics", "Ronald L. Graham", "Addison-Wesley", 1994, "mathematics", "combinatorics", "intermediate",
		"Recurrent Problems|Sums|Integer Functions|Number Theory|Binomial Coefficients|Special Numbers|Generating Functions|Discrete Probability|Asymptotics"},
	{"A First Course in Probability", "Sheldon Ross", "Pearson", 2018, "mathematics", "probability", "introductory",
		"Combinatorial Analysis|Axioms of Probability|Conditional Probability and Independence|Random Variables|Continuous Random Variables|Limit Theorems"},
	{"Principles of Mathematical Analysis", "Walter Rudin", "McGraw-Hill", 1976, "mathematics", "analysis", "advanced",
		"The Real and Complex Number Systems|Basic Topology|Numerical Sequences and Series|Continuity|Differentiation|The Riemann-Stieltjes Integral"},
	{"Calculus", "Michael Spivak", "Publish or Perish", 2008, "mathematics", "analysis", "introductory",
		"Basic Properties of Numbers|Functions|Limits|Continuous Functions|Derivatives|Integrals|Infinite Series"},
	{"Category Theory in Context", "Emily Riehl", "Dover Publications", 2016, "mathematics", "category-theory", "advanced",
		"Categories, Functors, Natural Transformations|Universal Properties and the Yoneda Lemma|Limits and Colimits|Adjunctions|Monads and their Algebras"},
	{"Visual Group Theory", "Nathan Carter", "MAA", 2009, "mathematics", "group-theory", "introductory",
		"What is a Group?|Cayley Diagrams|Why Study Groups?|Algebra at Last|Five Families|Subgroups|Products and Quotients"},
	{"Introduction to Electrodynamics", "David J. Griffiths", "Cambridge University Press", 2017, "physics", "electromagnetism", "intermediate",
		"Vector Analysis|Electrostatics|Potentials|Electric Fields in Matter|Magnetostatics|Electrodynamics|Electromagnetic Waves"},
	{"The Feynman Lectures on Physics, Volume I", "Richard P. Feynman", "Basic Books", 2011, "physics", "mechanics", "introductory",
		"Atoms in Motion|Conservation of Energy|Time and Distance|Probability|Newton's Laws of Dynamics"},
	{"Gödel, Escher, Bach", "Douglas R. Hofstadter", "Basic Books", 1999, "philosophy", "logic", "intermediate",
		"The MU-puzzle|Meaning and Form in Mathematics|Figure and Ground|Recursive Structures and Processes"},
	{"The Problems of Philosophy", "Bertrand Russell", "Oxford University Press", 1997, "philosophy", "epistemology", "introductory",
		"Appearance and Reality|The Existence of Matter|On Induction|Truth and Falsehood"},
	{"Foundation", "Isaac Asimov", "Del Rey", 1991, "fiction", "science-fiction", "", ""},
	{"The Left Hand of Darkness", "Ursula K. Le Guin", "Ace", 2000, "fiction", "science-fiction", "", ""},
	{"Solaris", "Stanisław Lem", "Mariner", 2002, "fiction", "science-fiction", "", ""},
}

func run(ctx context.Context, path string) error {
	st, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	defer st.Close()
	s := catalog.New(st)
	if have, err := s.ListBooks(ctx, catalog.Filter{Kind: catalog.KindAny}); err != nil || len(have) > 0 {
		return fmt.Errorf("%s is not empty (%v)", path, err)
	}

	topics := map[string]bool{}
	ids := map[string]uuid.UUID{}
	add := func(b catalog.Book) error {
		for _, slug := range b.Topics {
			if topics[slug] {
				continue
			}
			topics[slug] = true
			name := strings.ReplaceAll(slug, "-", " ")
			name = strings.ToUpper(name[:1]) + name[1:]
			if _, err := s.AddTopic(ctx, catalog.Topic{Name: name, Area: b.Area}); err != nil {
				return err
			}
		}
		res, err := s.AddBook(ctx, b)
		ids[b.Title] = res.ID
		return err
	}
	for _, d := range books {
		b := catalog.Book{
			Title: d.title, Authors: []catalog.Contributor{{Name: d.author}}, Publisher: d.publisher, PublishedYear: d.year,
			Area: d.area, Topics: strings.Split(d.topics, ","), Level: d.level,
			Copies: []catalog.Copy{{Format: catalog.FormatPhysical}},
		}
		if d.chapters != "" {
			for i, title := range strings.Split(d.chapters, "|") {
				b.TOC = append(b.TOC, catalog.TOCEntry{Kind: "chapter", Label: fmt.Sprint(i + 1), Title: title, PageStart: 1 + 30*i, PageEnd: 30 * (i + 1)})
			}
		}
		if d.title == "Designing Data-Intensive Applications" {
			b.Description = "How the systems that store and move data work, and the trade-offs between them."
			b.TOC[2].Children = []catalog.TOCEntry{
				{Label: "3.1", Title: "Data Structures That Power Your Database", PageStart: 61, PageEnd: 75},
				{Label: "3.2", Title: "Transaction Processing or Analytics?", PageStart: 76, PageEnd: 82},
				{Label: "3.3", Title: "Column-Oriented Storage", PageStart: 83, PageEnd: 90},
			}
		}
		if d.title == "Concrete Mathematics" || d.title == "Database System Concepts" {
			for i := range b.TOC {
				for n := range 7 {
					b.TOC[i].Children = append(b.TOC[i].Children, catalog.TOCEntry{
						Label: fmt.Sprintf("%d.%d", i+1, n+1), Title: fmt.Sprintf("Section %d", n+1), PageStart: b.TOC[i].PageStart + 4*n,
					})
				}
			}
		}
		if err := add(b); err != nil {
			return fmt.Errorf("%s: %w", d.title, err)
		}
	}
	fips := "FIPS 203: Module-Lattice-Based Key-Encapsulation Mechanism Standard"
	if err := add(catalog.Book{
		Title: fips, Authors: []catalog.Contributor{{Name: "National Institute of Standards and Technology"}},
		PublishedYear: 2024, Area: "computer-science", Topics: []string{"cryptography"}, Level: "advanced",
		Paper:  &catalog.Paper{Venue: "NIST", DOI: "10.6028/NIST.FIPS.203"},
		Copies: []catalog.Copy{{Format: catalog.FormatPDF, FilePath: "NIST.FIPS.203.pdf"}},
		TOC:    []catalog.TOCEntry{{Kind: "chapter", Label: "1", Title: "Introduction", PageStart: 1}},
	}); err != nil {
		return err
	}
	for _, p := range []struct {
		title, author, venue string
		year                 int
	}{
		{"Time, Clocks, and the Ordering of Events in a Distributed System", "Leslie Lamport", "Communications of the ACM", 1978},
		{"A Relational Model of Data for Large Shared Data Banks", "E. F. Codd", "Communications of the ACM", 1970},
	} {
		if err := add(catalog.Book{
			Title: p.title, Authors: []catalog.Contributor{{Name: p.author}}, PublishedYear: p.year, Area: "computer-science",
			Topics: []string{"distributed-systems"}, Paper: &catalog.Paper{Venue: p.venue},
			Copies: []catalog.Copy{{Format: catalog.FormatPDF}},
		}); err != nil {
			return err
		}
	}
	for _, w := range []struct{ title, author, priority, note string }{
		{"Database Internals", "Alex Petrov", "high", "Goes deeper into storage engines"},
		{"Types and Programming Languages", "Benjamin C. Pierce", "medium", "After the interpreter books"},
	} {
		if err := add(catalog.Book{
			Title: w.title, Authors: []catalog.Contributor{{Name: w.author}}, Area: "computer-science",
			Topics: []string{"databases"}, Wish: &catalog.Wish{Priority: w.priority, Note: w.note},
		}); err != nil {
			return err
		}
	}

	ddia, dsc, ostep := ids["Designing Data-Intensive Applications"], ids["Database System Concepts"], ids["Operating Systems: Three Easy Pieces"]
	for _, l := range []struct {
		from, to       uuid.UUID
		kind           catalog.RelationKind
		fromRef, toRef string
		note           string
	}{
		{ddia, dsc, catalog.RelCompanion, "3", "5", "The same B-trees, seen from the textbook side."},
		{ddia, ostep, catalog.RelCompanion, "7", "9", "Write-ahead logs are the journaling of file systems."},
		{ids["How to Prove It"], ids["Linear Algebra Done Right"], catalog.RelPrerequisite, "3", "1", "Proof techniques used from the first page."},
		{ids["Crafting Interpreters"], ids["Compilers: Principles, Techniques, and Tools"], catalog.RelFollowUp, "3", "3", "From a hand-written parser to the theory."},
	} {
		if err := s.LinkChapters(ctx, l.from, l.kind, l.to, l.fromRef, l.toRef, l.note); err != nil {
			return err
		}
	}

	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }
	for _, r := range []struct {
		title  string
		status catalog.ReadingStatus
		date   int
		rating int
	}{
		{"How to Prove It", catalog.ReadingFinished, -120, 5},
		{"The Go Programming Language", catalog.ReadingFinished, -60, 4},
		{"Introduction to Algorithms", catalog.ReadingWant, -5, 0},
		{"Linear Algebra Done Right", catalog.ReadingNow, -40, 0},
		{"Designing Data-Intensive Applications", catalog.ReadingNow, -25, 0},
	} {
		if _, err := s.SetReading(ctx, ids[r.title], catalog.ReadingChange{Status: r.status, Date: day(r.date), Rating: r.rating}); err != nil {
			return err
		}
	}
	for title, done := range map[string][]string{"Designing Data-Intensive Applications": {"1", "2", "3"}, "Linear Algebra Done Right": {"1", "2"}} {
		if _, err := s.MarkProgress(ctx, ids[title], catalog.ProgressMark{Entries: done, State: catalog.ProgressDone, Date: day(-9)}); err != nil {
			return err
		}
	}
	// A year of finished books and chapters, for the activity grid: busier
	// towards today.
	for i, title := range []string{"Calculus", "Visual Group Theory", "Structure and Interpretation of Computer Programs", "Crafting Interpreters", "A First Course in Probability", "The Pragmatic Programmer", "Computer Networking: A Top-Down Approach"} {
		b, err := s.GetBook(ctx, ids[title])
		if err != nil {
			return err
		}
		start := -350 + i*45
		if _, err := s.SetReading(ctx, b.ID, catalog.ReadingChange{Status: catalog.ReadingFinished, Date: day(min(start+60, -3)), Rating: 4}); err != nil {
			return err
		}
		n := 0
		for c := range b.TOC {
			// A chapter every few days.
			{
				n += 2 + (c*5+i)%6
				if _, err := s.MarkProgress(ctx, b.ID, catalog.ProgressMark{Entries: []string{b.TOC[c].ID.String()}, State: catalog.ProgressDone, Date: day(min(start+n, -3))}); err != nil {
					return err
				}
			}
		}
	}
	// Shorter sittings spread over the year, section by section.
	for i, title := range []string{"Concrete Mathematics", "Database System Concepts"} {
		b, err := s.GetBook(ctx, ids[title])
		if err != nil {
			return err
		}
		var sections []string
		for _, c := range b.TOC {
			for _, e := range c.Children {
				sections = append(sections, e.ID.String())
			}
		}
		for n, id := range sections[:len(sections)*2/3] {
			// Gaps of one to seven days, ending a few days ago.
			offset := -(len(sections)*2/3-n)*(4+i) - (n*n*7+i)%5 - 2
			if _, err := s.MarkProgress(ctx, b.ID, catalog.ProgressMark{Entries: []string{id}, State: catalog.ProgressDone, Date: day(offset)}); err != nil {
				return err
			}
		}
	}
	var last catalog.Note
	for _, n := range []catalog.NoteInput{
		{Entry: "3.1", Body: "An append-only log makes writes cheap; the price is paid at read time unless there is an index.", Source: "voice"},
		{Entry: "3.1", Body: "LSM-trees and B-trees are two answers to the same question: where do you pay, on writing or on reading? I want to draw how compaction works.", Source: "voice"},
		{Entry: "3.3", Body: "El almacenamiento por columnas tiene sentido cuando las consultas leen pocas columnas de muchísimas filas.", Lang: "es", BodyEN: "Column storage makes sense when queries read a few columns of very many rows.", Source: "voice"},
	} {
		if last, err = s.AddNote(ctx, ddia, n); err != nil {
			return err
		}
	}
	if _, err := s.AddFollowUps(ctx, []catalog.FollowUpInput{
		{Book: ddia.String(), Entry: "3.1", Kind: "practice", Text: "Draw how LSM-tree compaction works", TargetBook: ddia.String(), TargetEntry: "3.1"},
		{Book: ddia.String(), Note: last.ID.String(), Kind: "deeper", Text: "How query planners use column statistics", TargetBook: dsc.String(), TargetEntry: "7"},
	}); err != nil {
		return err
	}
	a := func(q, answer, outcome, feedback, section string) catalog.AnswerInput {
		return catalog.AnswerInput{Question: q, Answer: answer, Outcome: outcome, Feedback: feedback, Section: section}
	}
	if _, err := s.RecordReview(ctx, ddia.String(), "3", day(-8), []catalog.AnswerInput{
		a("Why are appends to a log so much faster than updating records in place?", "They are sequential writes, so the disk does not have to seek.", "good", "Right. Appending also makes crash recovery and concurrency simpler.", "3.1"),
		a("What does compaction do in an LSM-tree, and why is it needed?", "It merges segments and keeps the latest value of each key.", "good", "Correct: it also reclaims the space taken by old and deleted values.", "3.1"),
		a("What is a Bloom filter used for in a storage engine?", "", "missed", "It tells cheaply that a key is certainly not in a segment, which saves disk reads for keys that do not exist.", "3.1"),
	}); err != nil {
		return err
	}

	item := func(title, entry, note string) catalog.ItemInput {
		return catalog.ItemInput{Book: ids[title].String(), Entry: entry, Note: note}
	}
	p, err := s.SavePath(ctx, catalog.PathInput{
		Title: "Build a database from first principles",
		Goal:  "Understand storage engines and transactions well enough to write a small key-value store.",
		Gaps:  []string{"Distributed query execution: no owned book covers it in depth."},
		Steps: []catalog.StepInput{
			{Title: "Storage", Goal: "How data gets to disk and back.", Estimate: "3 weeks", Items: []catalog.ItemInput{
				item("Operating Systems: Three Easy Pieces", "7", "Why sequential access matters."),
				item("Designing Data-Intensive Applications", "3", "Logs, LSM-trees, B-trees."),
				item("Database System Concepts", "5", ""),
				item("Introduction to Algorithms", "8", "B-trees in detail."),
			}},
			{Title: "Transactions", Goal: "What survives a crash.", Estimate: "4 weeks", Items: []catalog.ItemInput{
				item("Designing Data-Intensive Applications", "7", ""),
				item("Operating Systems: Three Easy Pieces", "9", "Journaling."),
				item("Database System Concepts", "10", ""),
				{Task: "Write an append-only key-value store with crash recovery"},
			}},
		},
	})
	if err != nil {
		return err
	}
	_, err = s.MarkPath(ctx, p.ID, catalog.ProgressChange{Items: []string{p.Steps[0].Items[0].ID.String()}, Done: true, Date: day(-12)})
	return err
}
