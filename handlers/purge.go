package handlers

import (
	"errors"
	"log/slog"
	"slices"
	"strconv"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
	"github.com/lmittmann/tint"
)

var (
	endMessageFunc = func(endID snowflake.ID) func(discord.Message) bool {
		return func(message discord.Message) bool {
			return message.ID == endID
		}
	}
)

func (h *Handler) HandlePurge(_ discord.SlashCommandInteractionData, event *handler.CommandEvent) error {
	messageBuilder := discord.NewMessageCreate()
	purge := h.controller.Purge(event.Channel().ID())
	if purge == nil {
		h.controller.CreatePurge(event.Channel().ID(), event.User().ID)

		return event.CreateMessage(messageBuilder.
			WithContent("Would you like to run a simple or an advanced purge?").
			AddActionRow(
				discord.NewPrimaryButton("Simple purge", "/purge/simple"),
				discord.NewPrimaryButton("Advanced purge (range)", "/purge/advanced"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	if purge.UserID == event.User().ID {
		return event.CreateMessage(messageBuilder.
			WithContent("You already have a purge setup running."))
	}
	return event.CreateMessage(messageBuilder.
		WithContentf("This channel already has a purge setup running by <@%d>.", purge.UserID))
}

func (h *Handler) HandleSimple(_ discord.ButtonInteractionData, _ *handler.ComponentEvent) error {
	return nil
}

func (h *Handler) HandleAdvanced(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	return event.Modal(discord.NewModalCreate("purge", "Enter how many messages can be purged at once").AddLabel("Limit of messages to purge at once", discord.NewShortTextInput("limit").
		WithRequired(true).
		WithMaxLength(3)))
}

func (h *Handler) HandleCancel(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	h.controller.RemovePurge(event.Channel().ID())
	return event.UpdateMessage(discord.NewMessageUpdate().
		WithContent("Alright, purge has been canceled.").
		ClearComponents())
}

func (h *Handler) HandleLimit(event *handler.ModalEvent) error {
	messageBuilder := discord.NewMessageCreate()
	amount := event.Data.Text("limit")
	i, err := strconv.Atoi(amount)
	if err != nil || i <= 1 || i > 100 {
		return event.CreateMessage(messageBuilder.WithContent("Provide a number between 2 and 100."))
	}
	h.controller.SetBulkLimit(event.Channel().ID(), i)

	return event.CreateMessage(messageBuilder.
		WithContent(`Set a starting point by right clicking a message and hitting "**Set as start**".`).
		AddActionRow(discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleStart(data discord.MessageCommandInteractionData, event *handler.CommandEvent) error {
	messageBuilder := discord.NewMessageCreate()
	channelID := event.Channel().ID()
	purge := h.controller.Purge(channelID)
	jumpURL := data.TargetMessage().JumpURL()
	if purge.StartID == 0 {
		if ok := h.controller.SetStartID(purge, data.TargetID()); !ok {
			return event.CreateMessage(messageBuilder.
				WithContent("Message cannot be older than 2 weeks.").
				AddActionRow(discord.NewDangerButton("Cancel purge", "/purge/cancel")))
		}
		return event.CreateMessage(messageBuilder.
			WithContentf(`Start message has been set to %s. Now, specify a range and select your end message by right clicking a message and hitting "**Set as end**".`, jumpURL).
			AddActionRow(discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	if purge.StartID == data.TargetID() {
		return event.CreateMessage(messageBuilder.
			WithContent("This message already is the start message.").
			AddActionRow(discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	return event.CreateMessage(messageBuilder.
		WithContentf("You have already selected a [start message](%s). Do you want to use [this message](%s) as the start instead?",
			discord.MessageURL(*event.GuildID(), channelID, purge.StartID),
			jumpURL).
		AddActionRow(
			discord.NewPrimaryButton("No, keep the previous one.", "/purge/start-change/keep"),
			discord.NewPrimaryButton("Yes, change start to this one.", "/purge/start-change/"+data.TargetID().String()),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleStartKeep(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	channelID := event.Channel().ID()
	purge := h.controller.Purge(channelID)
	return event.CreateMessage(discord.NewMessageCreate().
		WithContentf("Alright, keeping [the current message](%s) as the start.", discord.MessageURL(*event.GuildID(), channelID, purge.StartID)).
		AddActionRow(
			discord.NewPrimaryButton("Run purge", "/purge/run"),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleStartChange(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	channelID := event.Channel().ID()
	purge := h.controller.Purge(channelID)
	messageBuilder := discord.NewMessageCreate()
	newID := snowflake.MustParse(event.Vars["new-id"])
	if newID == purge.StartID {
		return event.CreateMessage(messageBuilder.
			WithContent("Cannot set the start message to the end message.").
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	if ok := h.controller.SetStartID(purge, newID); !ok {
		return event.CreateMessage(messageBuilder.
			WithContent("Message cannot be older than 2 weeks.").
			AddActionRow(discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	return event.CreateMessage(messageBuilder.
		WithContentf("Alright, start message has been set to [this message](%s).", discord.MessageURL(*event.GuildID(), channelID, purge.StartID)).
		AddActionRow(
			discord.NewPrimaryButton("Run purge", "/purge/run"),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleEnd(data discord.MessageCommandInteractionData, event *handler.CommandEvent) error {
	messageBuilder := discord.NewMessageCreate()
	channelID := event.Channel().ID()
	purge := h.controller.Purge(channelID)
	if purge.StartID == 0 {
		return event.CreateMessage(messageBuilder.WithContent("Select the start message first."))
	}
	jumpURL := data.TargetMessage().JumpURL()
	if purge.EndID == 0 {
		if data.TargetID() == purge.StartID {
			return event.CreateMessage(messageBuilder.
				WithContent("Cannot set the end message to the start message.").
				AddActionRow(discord.NewDangerButton("Cancel purge", "/purge/cancel")))
		}
		if ok := h.controller.SetEndID(purge, data.TargetID()); !ok {
			return event.CreateMessage(messageBuilder.
				WithContent("Messages cannot be older than 2 weeks.").
				AddActionRow(discord.NewDangerButton("Cancel purge", "/purge/cancel")))
		}
		return event.CreateMessage(messageBuilder.
			WithContentf("End message has been set to %s.", jumpURL).
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	if purge.EndID == data.TargetID() {
		return event.CreateMessage(messageBuilder.WithContent("This message already is the end message."))
	}
	return event.CreateMessage(messageBuilder.
		WithContentf("You have already selected an [end message](%s). Do you want to use [this message](%s) as the end instead?",
			discord.MessageURL(*event.GuildID(), channelID, purge.StartID),
			jumpURL).
		AddActionRow(
			discord.NewPrimaryButton("No, keep the previous one.", "/purge/end-change/keep"),
			discord.NewPrimaryButton("Yes, change end to this one.", "/purge/end-change/"+data.TargetID().String()),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleEndKeep(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	channelID := event.Channel().ID()
	purge := h.controller.Purge(channelID)
	return event.CreateMessage(discord.NewMessageCreate().
		WithContentf("Alright, keeping [the current message](%s) as the end.", discord.MessageURL(*event.GuildID(), channelID, purge.EndID)).
		AddActionRow(
			discord.NewPrimaryButton("Run purge", "/purge/run"),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleEndChange(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	channelID := event.Channel().ID()
	purge := h.controller.Purge(channelID)
	messageBuilder := discord.NewMessageCreate()
	newID := snowflake.MustParse(event.Vars["new-id"])
	if newID == purge.StartID {
		return event.CreateMessage(messageBuilder.
			WithContent("Cannot set the end message to the start message.").
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	if ok := h.controller.SetEndID(purge, newID); !ok {
		return event.CreateMessage(messageBuilder.
			WithContent("Message cannot be older than 2 weeks.").
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	return event.CreateMessage(messageBuilder.
		WithContentf("Alright, end message has been set to [this message](%s).", discord.MessageURL(*event.GuildID(), channelID, purge.EndID)).
		AddActionRow(
			discord.NewPrimaryButton("Run purge", "/purge/run"),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleExclude(data discord.MessageCommandInteractionData, event *handler.CommandEvent) error {
	messageBuilder := discord.NewMessageCreate()
	purge := h.controller.Purge(event.Channel().ID())
	if purge == nil {
		return event.CreateMessage(messageBuilder.WithContent("There is no purge being set up."))
	}
	if purge.StartID == 0 {
		return event.CreateMessage(messageBuilder.WithContent("Select the start message first."))
	}
	if purge.EndID == 0 {
		return event.CreateMessage(messageBuilder.WithContent("Select the end message first."))
	}
	if data.TargetID() == purge.StartID {
		return event.CreateMessage(messageBuilder.
			WithContent("You cannot exclude the start message.").
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	if data.TargetID() == purge.EndID {
		return event.CreateMessage(messageBuilder.
			WithContent("You cannot exclude the end message.").
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	if (!purge.Forwards && (data.TargetID() > purge.StartID || data.TargetID() < purge.EndID)) || (purge.Forwards && (data.TargetID() < purge.StartID || data.TargetID() > purge.EndID)) {
		return event.CreateMessage(messageBuilder.
			WithContent("Message is out of the specified range.").
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}

	jumpURL := data.TargetMessage().JumpURL()
	if ok := h.controller.ExcludeMessage(purge, data.TargetID()); !ok {
		return event.CreateMessage(messageBuilder.
			WithContentf("[This message](%s) is already excluded.", jumpURL).
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	return event.CreateMessage(messageBuilder.
		WithContentf("Alright, [this message](%s) has been excluded.", jumpURL).
		AddActionRow(
			discord.NewPrimaryButton("Run purge", "/purge/run"),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleInclude(data discord.MessageCommandInteractionData, event *handler.CommandEvent) error {
	messageBuilder := discord.NewMessageCreate()
	purge := h.controller.Purge(event.Channel().ID())
	if purge == nil {
		return event.CreateMessage(messageBuilder.WithContent("There is no purge being set up."))
	}
	if purge.StartID == 0 {
		return event.CreateMessage(messageBuilder.WithContent("Select the start message first."))
	}
	if purge.EndID == 0 {
		return event.CreateMessage(messageBuilder.WithContent("Select the end message first."))
	}

	if ok := h.controller.IncludeMessage(purge, data.TargetID()); !ok {
		return event.CreateMessage(messageBuilder.
			WithContent("Messages have to be excluded to include them back.").
			AddActionRow(
				discord.NewPrimaryButton("Run purge", "/purge/run"),
				discord.NewDangerButton("Cancel purge", "/purge/cancel")))
	}
	return event.CreateMessage(messageBuilder.
		WithContentf("Alright, [this message](%s) will not be excluded.", data.TargetMessage().JumpURL()).
		AddActionRow(
			discord.NewPrimaryButton("Run purge", "/purge/run"),
			discord.NewDangerButton("Cancel purge", "/purge/cancel")))
}

func (h *Handler) HandleRun(_ discord.ButtonInteractionData, event *handler.ComponentEvent) error {
	messageBuilder := discord.NewMessageCreate()
	purge := h.controller.Purge(event.Channel().ID())
	if purge == nil {
		return event.CreateMessage(messageBuilder.WithContent("There is no purge being set up."))
	}
	if purge.StartID == 0 {
		return event.CreateMessage(messageBuilder.WithContent("Select the start message first."))
	}
	if purge.EndID == 0 {
		return event.CreateMessage(messageBuilder.WithContent("Select the end message first."))
	}
	if purge.Running {
		return event.CreateMessage(messageBuilder.WithContent("Your purge is already running."))
	}
	purge.Running = true
	go func() {
		client := event.Client().Rest
		page := client.GetMessagesPage(event.Channel().ID(), purge.StartID, purge.BulkLimit)
		pageFunc := page.Previous
		if purge.Forwards {
			pageFunc = page.Next
		}
		excluded := purge.Excluded()
		var total int
		for i := 0; ; i++ {
			if !pageFunc() {
				if !errors.Is(page.Err, rest.ErrNoMorePages) {
					_, err := event.CreateFollowupMessage(messageBuilder.WithContentf("There was an error while purging: **%s**.", page.Err.Error()))
					if err != nil {
						slog.Error("error while responding with a purge error", tint.Err(err))
					}
					slog.Error("error while running a purge", slog.Any("channel.id", event.Channel().ID()), tint.Err(page.Err))
				}
				return
			}
			messageIDs := make([]snowflake.ID, 0, len(page.Items))
			for _, message := range page.Items {
				if (purge.Forwards && message.ID > purge.EndID) || (!purge.Forwards && message.ID < purge.EndID) { // ignore if fetched but over the end message
					continue
				}
				if !slices.Contains(excluded, message.ID) {
					messageIDs = append(messageIDs, message.ID)
				}
			}
			if err := client.BulkDeleteMessages(event.Channel().ID(), messageIDs); err != nil {
				if _, err := event.CreateFollowupMessage(messageBuilder.WithContentf("There was an error while trying to bulk delete: **%s**", err.Error())); err != nil {
					slog.Error("error while responding with a bulk delete error", tint.Err(err))
				}
				slog.Error("error while running a bulk delete", slog.Any("channel.id", event.Channel().ID()), tint.Err(err))
				return
			}
			total += len(messageIDs)
			_, err := event.CreateFollowupMessage(messageBuilder.WithContentf("Purged bulk **%d**.. (messages purged so far: **%d**)", i+1, total))
			if err != nil {
				slog.Error("error while responding with a purge bulk update", tint.Err(err))
				return
			}

			if slices.ContainsFunc(page.Items, endMessageFunc(purge.EndID)) {
				_, err := event.CreateFollowupMessage(messageBuilder.WithContentf("All messages have been purged. Total count: **%d**", total))
				if err != nil {
					slog.Error("error while responding with a purge end update", tint.Err(err))
				}
				h.controller.RemovePurge(event.Channel().ID())
				return
			}
		}
	}()
	return event.CreateMessage(messageBuilder.WithContent("Running purge.."))
}
