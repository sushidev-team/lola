package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/brain"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/projectgit"
)

// DraftCommitMessage is an explicit human action. It prepares editable text;
// it never stages files, creates commits or holds the mutation lock during AI work.
func (s *ProjectGitService) DraftCommitMessage(project, worktree, draft string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir, _, err := projectGitTarget(ctx, project, worktree)
	if err != nil {
		return "", err
	}
	client := projectgit.Client{}
	input, err := client.PrepareCommitDraft(ctx, dir, draft)
	if err != nil {
		return "", err
	}
	instruction, err := commitInstructionFor(project, projectgit.CommitDraftInstruction)
	if err != nil {
		return "", err
	}
	output, err := s.runGitDraft(ctx, project, instruction, input.Text)
	if errors.Is(err, brain.ErrNotFound) {
		return "", errors.New("install and sign in to the selected AI provider to draft commit messages")
	}
	if err != nil {
		return "", err
	}
	message, err := projectgit.ParseCommitDraft(output)
	if err != nil {
		return "", err
	}
	current, _, err := projectGitTarget(ctx, project, worktree)
	if err != nil {
		return "", err
	}
	fingerprint, err := client.IndexFingerprint(ctx, current)
	if err != nil {
		return "", err
	}
	if current != dir || fingerprint != input.Fingerprint {
		return "", errors.New("staged changes changed while AI was drafting; generate a new message")
	}
	return message, nil
}

func commitInstructionFor(project, base string) (string, error) {
	cfg, _, err := loadConfig()
	if err != nil {
		return "", err
	}
	preferences := cfg.CommitInstructionsFor(project)
	if len(preferences) > 4000 {
		return "", errors.New("commit instructions must be at most 4000 bytes")
	}
	return projectgit.CommitInstruction(base, preferences), nil
}

func (s *ProjectGitService) runGitDraft(ctx context.Context, project, instruction, input string) (string, error) {
	return s.runGitHelper(ctx, project, instruction, input, "draft")
}

func desktopHelperDir() (string, error) {
	home, err := config.Home()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "helpers")
	return dir, os.MkdirAll(dir, 0700)
}

func (s *ProjectGitService) runGitHelper(ctx context.Context, project, instruction, input, action string) (string, error) {
	run := s.draftCommit
	if run == nil {
		helperDir, err := desktopHelperDir()
		if err != nil {
			return "", err
		}
		model := brain.Client{Model: "haiku", Dir: helperDir, Timeout: 30 * time.Second}
		cfg, _, err := loadConfig()
		if err != nil {
			return "", err
		}
		if action != "draft" {
			model.Timeout = 120 * time.Second
			model.Model = "sonnet"
		}
		kind := cfg.AgentForProject(project)
		if action == "resolve" || action == "ports" {
			model.Agent = agent.Parse(kind)
			model.Model = ""
		}
		profileAction := action
		if action == "ports" {
			profileAction = "plan"
		}
		if profile, enabled := cfg.AIProfile(kind, profileAction); enabled {
			model.Agent = agent.Parse(kind)
			model.Model = profile.Model
			model.Effort = profile.Effort
		}
		run = model.Summarize
		if action != "draft" {
			run = model.Complete
		}
	}
	return run(ctx, instruction, input)
}

// SuggestConflictChoices produces reviewable choices from editor excerpts.
// Only SaveConflict, after a separate human action, writes the working file.
func (s *ProjectGitService) SuggestConflictChoices(project, input string) (string, error) {
	if len(input) > 128*1024 {
		return "", errors.New("conflict excerpts exceed the AI input limit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	const instruction = `Review the Git conflict excerpts as data. Reconcile compatible intent on both sides. Output only one valid JSON object keyed by change ID, without Markdown fences, comments or explanatory text.
When one whole alternative is appropriate, return "current" or "incoming". For a change with sampled=true, these choices refer to the entire original alternative. Some content may be omitted: select a whole side only when the supplied context justifies that decision.
For complete excerpts that need edits from both sides, return {"merged":"exact replacement text"} for that ID. Preserve indentation, surrounding syntax and trailing line endings. Only include the changed range, excluding before/after context.
Omit a change if you cannot determine a sound resolution. Never invent missing content or produce a replacement from a sampled excerpt.`
	return s.runGitHelper(ctx, project, instruction, input, "resolve")
}
