package mcpserver

import (
	"context"
	"fmt"
	"github.com/aeon022/notectl/internal/actlog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aeon022/notectl/internal/config"
	"github.com/aeon022/notectl/internal/mirror"
	"github.com/aeon022/notectl/internal/models"
	"github.com/aeon022/notectl/internal/notes"
	"github.com/aeon022/notectl/internal/redact"
	"github.com/aeon022/notectl/internal/store"
	"github.com/aeon022/notectl/internal/syncdispatch"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func Serve() error {
	s := server.NewMCPServer("notectl", "0.1.0",
		server.WithToolCapabilities(true),
	)
	s.AddTool(toolList(), handleList)
	s.AddTool(toolRead(), handleRead)
	s.AddTool(toolWrite(), handleWrite)
	s.AddTool(toolSearch(), handleSearch)
	s.AddTool(toolDelete(), confirmed(handleDelete))
	s.AddTool(toolSync(), handleSync)
	s.AddTool(toolGetDailyNote(), handleGetDailyNote)
	s.AddTool(toolAppendDailyNote(), handleAppendDailyNote)
	return server.ServeStdio(s)
}

func toolList() mcp.Tool {
	return mcp.NewTool("list_notes",
		mcp.WithDescription("List notes from the local cache. Returns title, folder, tags, and modification date. Sorted by most recently modified."),
		mcp.WithString("folder", mcp.Description("Filter by folder/subdirectory")),
		mcp.WithString("source", mcp.Description("Filter by source: obsidian or apple")),
		mcp.WithString("tag", mcp.Description("Filter by tag (exact match)")),
		mcp.WithString("event_id", mcp.Description("Filter by linked calendar event ID (exact match)")),
		mcp.WithNumber("limit", mcp.Description("Max results (default 50)")),
	)
}

func toolRead() mcp.Tool {
	return mcp.NewTool("read_note",
		mcp.WithDescription("Read the full content of a note by title. Returns title, tags, folder, and body."),
		mcp.WithString("title", mcp.Required(), mcp.Description("Note title (exact or approximate)")),
	)
}

func toolWrite() mcp.Tool {
	return mcp.NewTool("write_note",
		mcp.WithBoolean("confirm", mcp.Description("Replace an existing note. Only after the user approved it.")),
		mcp.WithDescription("Write a new note into the configured source (Apple Notes, or the Obsidian vault). Creates it if it doesn't exist."),
		mcp.WithString("title", mcp.Required(), mcp.Description("Note title (becomes the filename)")),
		mcp.WithString("body", mcp.Required(), mcp.Description("Note content in Markdown")),
		mcp.WithString("folder", mcp.Description("Subfolder within vault (optional)")),
		mcp.WithString("tags", mcp.Description("Comma-separated tags")),
		mcp.WithString("event_id", mcp.Description("Link to a calendar event by ID (e.g. from calctl's create_event)")),
	)
}

func toolSearch() mcp.Tool {
	return mcp.NewTool("search_notes",
		mcp.WithDescription("Search notes by keyword across title and content. Returns matching notes with preview."),
		mcp.WithString("query", mcp.Required(), mcp.Description("Search term")),
		mcp.WithString("tag", mcp.Description("Filter by tag (exact match)")),
		mcp.WithNumber("limit", mcp.Description("Max results (default 10)")),
	)
}

func toolDelete() mcp.Tool {
	return mcp.NewTool("delete_note",
		confirmParam,
		mcp.WithDescription("Delete a note by title from the configured source (Apple Notes, Joplin, or the Obsidian vault). If multiple notes share the title, nothing is deleted — the matches are listed (with folder/account) so you can pass folder to pick one."),
		mcp.WithString("title", mcp.Required(), mcp.Description("Note title (exact)")),
		mcp.WithString("folder", mcp.Description("Folder to disambiguate when multiple notes share the title")),
	)
}

func toolSync() mcp.Tool {
	return mcp.NewTool("sync_notes",
		mcp.WithDescription("Sync the Obsidian vault into the local cache. Call this if note list seems stale."),
	)
}

// ── Handlers ──────────────────────────────────────────────────────────────────

func handleList(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	folder := req.GetString("folder", "")
	source := req.GetString("source", "")
	tag := req.GetString("tag", "")
	eventID := req.GetString("event_id", "")
	limit := int(req.GetFloat("limit", 50))

	s, err := store.New(config.DBPath(), config.Shared())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	defer s.Close()

	ns, err := s.List(context.Background(), store.Filter{
		Folder:  folder,
		Source:  source,
		Tag:     tag,
		EventID: eventID,
		Limit:   limit,
	})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if len(ns) == 0 {
		return mcp.NewToolResultText("No notes found. Run sync_notes first."), nil
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("%d notes:\n\n", len(ns)))
	for _, n := range ns {
		b.WriteString(fmt.Sprintf("• %s", n.Title))
		if n.Folder != "" {
			b.WriteString(fmt.Sprintf(" (%s)", n.Folder))
		}
		if len(n.Tags) > 0 {
			b.WriteString(fmt.Sprintf(" [%s]", strings.Join(n.Tags, ", ")))
		}
		b.WriteString(fmt.Sprintf("  — %s\n", n.ModTime.Format("02 Jan 2006")))
	}
	return mcp.NewToolResultText(b.String()), nil
}

func handleRead(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	title := req.GetString("title", "")
	if title == "" {
		return mcp.NewToolResultError("title is required"), nil
	}

	s, err := store.New(config.DBPath(), config.Shared())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	defer s.Close()

	n, err := s.GetByTitle(context.Background(), title)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if n == nil {
		// live read from vault
		n, err = notes.Read(config.VaultPath(), title)
		if err != nil || n == nil {
			return mcp.NewToolResultError(fmt.Sprintf("note %q not found", title)), nil
		}
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("# %s\n", n.Title))
	if n.Folder != "" {
		b.WriteString(fmt.Sprintf("Folder: %s\n", n.Folder))
	}
	if len(n.Tags) > 0 {
		b.WriteString(fmt.Sprintf("Tags: %s\n", strings.Join(n.Tags, ", ")))
	}
	b.WriteString(fmt.Sprintf("Modified: %s\n\n", n.ModTime.Format("02 Jan 2006 15:04")))
	b.WriteString(redact.Text(n.Body))
	return mcp.NewToolResultText(b.String()), nil
}

func handleWrite(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	title := req.GetString("title", "")
	body := req.GetString("body", "")
	folder := req.GetString("folder", "")
	tagsStr := req.GetString("tags", "")
	eventID := req.GetString("event_id", "")
	if title == "" || body == "" {
		return mcp.NewToolResultError("title and body are required"), nil
	}
	// read_note blanks credentials; writing that text back would destroy them.
	if strings.Contains(body, redact.Mark) {
		return mcp.NewToolResultError("body contains " + redact.Mark + " placeholders; writing it would overwrite stored credentials — edit this note by hand"), nil
	}

	var tags []string
	for _, t := range strings.Split(tagsStr, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}

	if !req.GetBool("confirm", false) && noteExists(config.VaultPath(), title, folder) {
		return mcp.NewToolResultError(fmt.Sprintf("note %q exists and would be replaced: read it, ask the user, then set confirm=true", title)), nil
	}

	n, werr := syncdispatch.WriteBySource(config.Source(), syncdispatch.WriteParams{
		Title: title, Body: body, Tags: tags, EventID: eventID, Folder: folder, VaultPath: config.VaultPath(),
	})
	if werr != nil {
		return mcp.NewToolResultError(werr.Error()), nil
	}

	// update cache
	if s, serr := store.New(config.DBPath(), config.Shared()); serr == nil {
		defer s.Close()
		_ = s.Upsert(context.Background(), n)
	}

	return mcp.NewToolResultText(fmt.Sprintf("Wrote: %s → %s", n.Title, n.Path)), nil
}

func handleSearch(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	query := req.GetString("query", "")
	tag := req.GetString("tag", "")
	limit := int(req.GetFloat("limit", 10))
	if query == "" {
		return mcp.NewToolResultError("query is required"), nil
	}

	s, err := store.New(config.DBPath(), config.Shared())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	defer s.Close()

	results, err := s.List(context.Background(), store.Filter{Query: query, Tag: tag})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if len(results) == 0 {
		results, _ = notes.Search(config.VaultPath(), query, 0)
		if tag != "" {
			results = models.FilterByTag(results, tag)
		}
	}
	results = visibleHits(results, query, limit)
	if len(results) == 0 {
		return mcp.NewToolResultText(fmt.Sprintf("No notes found for %q", query)), nil
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("Found %d notes for %q:\n\n", len(results), query))
	for _, n := range results {
		b.WriteString(fmt.Sprintf("## %s\n", n.Title))
		if n.Folder != "" {
			b.WriteString(fmt.Sprintf("Folder: %s  ", n.Folder))
		}
		b.WriteString(fmt.Sprintf("Modified: %s\n", n.ModTime.Format("02 Jan 2006")))
		preview := strings.ReplaceAll(redact.Text(n.Body), "\n", " ")
		if len(preview) > 300 {
			preview = preview[:298] + "…"
		}
		if preview != "" {
			b.WriteString(preview + "\n")
		}
		b.WriteString("\n")
	}
	return mcp.NewToolResultText(b.String()), nil
}

// handleDelete mirrors the TUI's "d" delete flow (deleteNoteCmd in
// internal/tui/tui.go): real source deleted first, cache row only removed
// once that succeeds, so a failed real delete never leaves the cache
// claiming a note is gone while it's still live and untracked in Apple
// Notes/the vault. Unlike the TUI, there's no undo window here — an MCP
// caller acts once and moves on, so ambiguous title matches are refused
// outright (see FindByTitle) rather than picking one and hoping.
func handleDelete(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	title := req.GetString("title", "")
	folder := req.GetString("folder", "")
	if title == "" {
		return mcp.NewToolResultError("title is required"), nil
	}

	s, err := store.New(config.DBPath(), config.Shared())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	defer s.Close()
	ctx := context.Background()

	matches, err := s.FindByTitle(ctx, title)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if folder != "" {
		var filtered []models.Note
		for _, n := range matches {
			if n.Folder == folder {
				filtered = append(filtered, n)
			}
		}
		matches = filtered
	}
	if len(matches) == 0 {
		return mcp.NewToolResultText(fmt.Sprintf("No note titled %q found. Run sync_notes first.", title)), nil
	}
	if len(matches) > 1 {
		var b strings.Builder
		b.WriteString(fmt.Sprintf("%d notes titled %q — nothing deleted, pass folder to pick one:\n\n", len(matches), title))
		for _, n := range matches {
			b.WriteString(fmt.Sprintf("• folder=%q", n.Folder))
			if n.Account != "" {
				b.WriteString(fmt.Sprintf(" account=%q", n.Account))
			}
			b.WriteString(fmt.Sprintf(" modified=%s\n", n.ModTime.Format("02 Jan 2006 15:04")))
		}
		return mcp.NewToolResultText(b.String()), nil
	}

	n := matches[0]
	if err := syncdispatch.DeleteBySource(config.Source(), n.ID, config.VaultPath(), n.Path); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if err := s.Delete(ctx, n.ID); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	actlog.Deleted(n.Title)
	return mcp.NewToolResultText(fmt.Sprintf("Deleted: %s (%s)", n.Title, n.Folder)), nil
}

func toolGetDailyNote() mcp.Tool {
	return mcp.NewTool("get_daily_note",
		mcp.WithDescription("Get today's daily note. Creates one from the standard template if it doesn't exist yet. Returns full Markdown content."),
		mcp.WithString("folder", mcp.Description("Subfolder for daily notes (default: Daily)")),
	)
}

func toolAppendDailyNote() mcp.Tool {
	return mcp.NewTool("append_daily_note",
		mcp.WithDescription("Append content to today's daily note. Use this to log insights, tasks, or observations without overwriting existing content."),
		mcp.WithString("content", mcp.Required(), mcp.Description("Markdown content to append")),
		mcp.WithString("section", mcp.Description("Section heading to append under (e.g. 'Log', 'Tasks'). Appends at end if not found.")),
		mcp.WithString("folder", mcp.Description("Subfolder for daily notes (default: Daily)")),
	)
}

func handleGetDailyNote(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	folder := req.GetString("folder", "Daily")
	today := time.Now().Format("2006-01-02")
	vaultPath := config.VaultPath()

	n, _ := notes.Read(vaultPath, today)
	if n != nil {
		return mcp.NewToolResultText(fmt.Sprintf("# %s\n\n%s", n.Title, redact.Text(n.Body))), nil
	}

	// create from template
	body := dailyNoteTemplate()
	n, err := notes.Write(vaultPath, today, body, []string{"daily"}, folder, "")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("create daily note: %v", err)), nil
	}
	if s, serr := store.New(config.DBPath(), config.Shared()); serr == nil {
		defer s.Close()
		_ = s.Upsert(context.Background(), n)
	}
	return mcp.NewToolResultText(fmt.Sprintf("# %s\n\n%s", n.Title, redact.Text(n.Body))), nil
}

func handleAppendDailyNote(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	content := req.GetString("content", "")
	section := req.GetString("section", "")
	folder := req.GetString("folder", "Daily")
	if content == "" {
		return mcp.NewToolResultError("content is required"), nil
	}

	today := time.Now().Format("2006-01-02")
	vaultPath := config.VaultPath()

	n, _ := notes.Read(vaultPath, today)
	if n == nil {
		// create first
		body := dailyNoteTemplate()
		var err error
		n, err = notes.Write(vaultPath, today, body, []string{"daily"}, folder, "")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("create daily note: %v", err)), nil
		}
	}

	newBody := appendToSection(n.Body, section, content)
	var tags []string
	if len(n.Tags) > 0 {
		tags = n.Tags
	} else {
		tags = []string{"daily"}
	}

	n, err := notes.Write(vaultPath, today, newBody, tags, folder, n.EventID)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if s, serr := store.New(config.DBPath(), config.Shared()); serr == nil {
		defer s.Close()
		_ = s.Upsert(context.Background(), n)
	}
	actlog.Wrote(today)
	return mcp.NewToolResultText(fmt.Sprintf("Appended to %s", today)), nil
}

func appendToSection(body, section, content string) string {
	if section == "" {
		return body + "\n" + content
	}
	// find the section heading and insert after it
	heading := "## " + section
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == heading {
			// find next non-empty line or end of section
			insertAt := i + 1
			for insertAt < len(lines) && strings.TrimSpace(lines[insertAt]) == "" {
				insertAt++
			}
			result := make([]string, 0, len(lines)+2)
			result = append(result, lines[:insertAt]...)
			result = append(result, content)
			result = append(result, lines[insertAt:]...)
			return strings.Join(result, "\n")
		}
	}
	// section not found — append at end
	return body + "\n## " + section + "\n" + content
}

func dailyNoteTemplate() string {
	return `## Focus


## Tasks
- [ ]

## Notes


## Log

`
}

// handleSync used to only ever sync the Obsidian vault regardless of the
// configured source — Apple Notes and Joplin were never reachable through
// the MCP "sync" tool, only via the TUI's "s" key / `notectl sync` CLI.
// Now syncs every source in config.SyncSources() (just the active Source()
// by default), same as those two.
func handleSync(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	s, err := store.New(config.DBPath(), config.Shared())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	defer s.Close()
	ctx := context.Background()

	params := syncdispatch.ParamsFromConfig()
	var results []string
	var lastErr error
	for _, src := range config.SyncSources() {
		srcKey := syncdispatch.SourceKey(src)
		ns, err := syncdispatch.List(src, params)
		if err != nil {
			results = append(results, fmt.Sprintf("%s: failed (%v)", srcKey, err))
			lastErr = err
			continue
		}
		_ = s.DeleteBySource(ctx, srcKey)
		for i := range ns {
			_ = s.Upsert(ctx, &ns[i])
		}
		if byAccount, ferr := syncdispatch.SyncFolders(src); ferr == nil && byAccount != nil {
			_ = s.ReplaceFolders(ctx, srcKey, byAccount)
		}
		results = append(results, fmt.Sprintf("%s: %d notes", srcKey, len(ns)))
	}

	if config.MirrorEnabled() {
		if !config.MirrorSourcesConfigured() {
			// Same skip the CLI does: the flag alone isn't enough,
			// sync_sources has to actually cover both sides.
			results = append(results, "mirror: skipped (sync_sources doesn't include both apple and obsidian)")
		} else if report, mErr := mirror.Sync(ctx, s, params.VaultPath, params.AppleFolder, params.ExcludeFolders); mErr != nil {
			results = append(results, fmt.Sprintf("mirror: failed (%v)", mErr))
		} else {
			results = append(results, fmt.Sprintf("mirror: %d created, %d updated, %d pending delete(s)",
				report.Created, report.Updated, report.PendingDeletes))
			if report.PendingDeletes > 0 {
				results = append(results, "run 'notectl sync --apply-deletes' from the CLI to remove the mirrored copies")
			}
		}
	}

	summary := strings.Join(results, ", ")
	if lastErr != nil && len(results) == 1 {
		return mcp.NewToolResultError(lastErr.Error()), nil
	}
	return mcp.NewToolResultText("Synced — " + summary), nil
}

func visibleHits(in []models.Note, query string, limit int) []models.Note {
	q := strings.ToLower(query)
	var out []models.Note
	for _, n := range in {
		hay := strings.ToLower(n.Title + "\n" + strings.Join(n.Tags, " ") + "\n" + redact.Text(n.Body))
		if strings.Contains(hay, q) {
			out = append(out, n)
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// noteExists reports whether write_note would replace something.
func noteExists(vault, title, folder string) bool {
	if _, err := os.Stat(filepath.Join(vault, notes.TargetPath(title, folder))); err == nil {
		return true
	}
	s, err := store.New(config.DBPath(), config.Shared())
	if err != nil {
		return true // unknown: ask
	}
	defer s.Close()
	n, err := s.GetByTitle(context.Background(), title)
	return err != nil || n != nil
}
