package control

import (
	"context"
	"fmt"
	"strings"

	"reasonix/internal/agent"
	"reasonix/internal/config"
	"reasonix/internal/i18n"
)

type turnImages struct {
	userImages []string
	candidates []string
	skipped    []error
}

func (t *turnImages) unreadable() int {
	if t == nil || len(t.userImages) > 0 {
		return 0
	}
	return len(t.candidates)
}

func (t *turnImages) reasons() string {
	parts := make([]string, 0, len(t.skipped))
	for _, err := range t.skipped {
		parts = append(parts, err.Error())
	}
	return strings.Join(parts, "; ")
}

func (c *Controller) resolveTurnImages(line string) *turnImages {
	candidates, skipped := c.resolveInputImageCandidates(line)
	images := &turnImages{candidates: candidates, skipped: skipped}
	if c.imageInputEnabled() {
		images.userImages = candidates
	}
	return images
}

func (c *Controller) prepareOrchestratedTurnImages(turn orchestratedTurn) orchestratedTurn {
	turn.images = c.resolveTurnImages(turn.imageReferenceInput())
	return turn
}

func (c *Controller) imagesForOrchestratedTurn(ctx context.Context, turn orchestratedTurn) *turnImages {
	if turn.images != nil {
		return turn.images
	}
	if turn.goalContinuation != nil {
		return &turnImages{candidates: agent.SubagentImageCandidates(ctx)}
	}
	return c.resolveTurnImages(turn.imageReferenceInput())
}

func (c *Controller) withTurnImages(ctx context.Context, line string) (context.Context, *turnImages) {
	images := c.resolveTurnImages(line)
	ctx = agent.WithUserImages(ctx, images.userImages)
	return c.withVisionRouting(agent.WithSubagentImageCandidates(ctx, images.candidates)), images
}

func (c *Controller) withVisionRouting(ctx context.Context) context.Context {
	cfg, err := config.LoadForRoot(c.workspaceRoot)
	if err != nil || cfg == nil || strings.TrimSpace(cfg.Agent.VisionModel) == "" {
		return ctx
	}
	return agent.WithVisionRouting(ctx, cfg.Agent.VisionModel, func(child string) bool {
		if strings.TrimSpace(child) == "" {
			child = c.modelRef
		}
		entry, ok := cfg.ResolveModel(child)
		return ok && config.EffectiveVision(entry)
	})
}

func (turn orchestratedTurn) imageReferenceInput() string {
	if strings.TrimSpace(turn.imageRefs) != "" {
		return turn.imageRefs
	}
	return turn.raw
}

func (c *Controller) runTurnLoopWithImageRefsRawDisplay(ctx context.Context, input, raw, imageRefs, display string) error {
	return newTurnOrchestrator(c).runTurnLoopWithImageRefsRawDisplay(ctx, input, raw, imageRefs, display)
}

func (c *Controller) runTurnLoopWithFrozenImagesRawDisplay(ctx context.Context, input, raw, display string, images []string) error {
	return newTurnOrchestrator(c).runTurnLoopWithFrozenImagesRawDisplay(ctx, input, raw, display, images)
}

func (c *Controller) runEditedGoalLoopWithImageRefsRawDisplay(ctx context.Context, input, raw, imageRefs, display, original string) error {
	return newTurnOrchestrator(c).runEditedGoalLoopWithImageRefsRawDisplay(ctx, input, raw, imageRefs, display, original)
}

const ImageRoutingTag = "attached-images"

func (c *Controller) imageRoutingNote(n int) string {
	if n <= 0 {
		return ""
	}
	reader := c.visionModelRef()
	if reader == "" {
		return fmt.Sprintf(
			"<%s>\nThe user attached %d image(s). This model cannot read images, so they are not in your context, "+
				"and no vision model is configured to read them for you.\n"+
				"Say so plainly, or use an OCR/image tool if one is available for the local path. "+
				"Never answer as if no image was attached, and never guess what it shows.\n</%s>\n\n",
			ImageRoutingTag, n, ImageRoutingTag)
	}
	return fmt.Sprintf(
		"<%s>\nThe user attached %d image(s). This model cannot read images, so they are not in your context.\n"+
			"Delegate with read_only_task: the attachments are handed to %s, which reads them, automatically.\n"+
			"Do not OCR them yourself and do not write a script to do it — that path is configured and working. "+
			"Never answer as if no image was attached, and never guess what it shows.\n</%s>\n\n",
		ImageRoutingTag, n, reader, ImageRoutingTag)
}

func (c *Controller) visionModelRef() string {
	cfg, err := config.LoadForRoot(c.workspaceRoot)
	if err != nil || cfg == nil {
		return ""
	}
	return strings.TrimSpace(cfg.Agent.VisionModel)
}

func (c *Controller) bindOrchestratedTurnImages(ctx context.Context, turn orchestratedTurn) (context.Context, *turnImages) {
	images := c.imagesForOrchestratedTurn(ctx, turn)
	ctx = agent.WithUserImages(ctx, images.userImages)
	ctx = agent.WithSubagentImageCandidates(ctx, images.candidates)
	return ctx, images
}

func (c *Controller) imageRoutingPrefix(images *turnImages) string {
	c.noticeUnfitImages(images)
	note := c.unfitImagesNote(images)
	if unreadable := images.unreadable(); unreadable > 0 {
		c.notice(c.imagesNotReadableNotice(unreadable))
		note += c.imageRoutingNote(unreadable)
	}
	return note
}

func (c *Controller) noticeUnfitImages(images *turnImages) {
	if images == nil || len(images.skipped) == 0 {
		return
	}
	c.notice(fmt.Sprintf(i18n.M.ImagesUnfit, len(images.skipped), images.reasons()))
}

func (c *Controller) unfitImagesNote(images *turnImages) string {
	if images == nil || len(images.skipped) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"<%s>\nThe user attached %d image(s) that could not be sent to any model: %s\n"+
			"Say so plainly and name what would fix it. Never answer as if nothing was attached, "+
			"and never guess what the image shows.\n</%s>\n\n",
		ImageRoutingTag, len(images.skipped), images.reasons(), ImageRoutingTag)
}

func (c *Controller) imagesNotReadableNotice(unreadable int) string {
	if c.visionModelRef() != "" {
		return fmt.Sprintf(i18n.M.ImagesNotReadable, unreadable)
	}
	if offer := c.firstVisionModelRef(); offer != "" {
		return fmt.Sprintf(i18n.M.ImagesNeedVisionRole, unreadable, offer)
	}
	return fmt.Sprintf(i18n.M.ImagesDropped, unreadable)
}

func (c *Controller) firstVisionModelRef() string {
	cfg, err := config.LoadForRoot(c.workspaceRoot)
	if err != nil || cfg == nil {
		return ""
	}
	return cfg.FirstVisionModelRef()
}
