package handlers

import (
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
)

func (h *Handler) MiddlewareButtonUser() handler.Middleware {
	return func(next handler.Handler) handler.Handler {
		return func(event *handler.InteractionEvent) error {
			messageBuilder := discord.NewMessageCreate().WithEphemeral(true)
			purge := h.controller.Purge(event.Channel().ID())
			if purge == nil {
				return event.CreateMessage(messageBuilder.WithContent("There is no purge being set up."))
			}
			if purge.UserID != event.User().ID {
				return event.CreateMessage(messageBuilder.WithContent("You cannot interact with purge setups of other users."))
			}
			if purge.Running {
				return event.CreateMessage(messageBuilder.WithContent("Your purge is already running."))
			}
			return next(event)
		}
	}
}
