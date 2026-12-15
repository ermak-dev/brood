package server

import (
	"context"
	"encoding/json"
	"errors"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

// Публичные исходы канала оператора к агенту: их текст читает клиент.
// Отключённый адресат — отказ команды: сообщение не отправлено.
var (
	errRecipientOffline    = command.Refuse(nil, "not sent: the agent is not connected; check its state with agents")
	errDeliveryUnconfirmed = command.Refuse(nil, "the agent did not confirm the delivery; the message may have arrived, check with tail before sending again")
)

// errMessageNotSent — гость ответил notSent (#244): сообщение до сессии
// Claude заведомо не дошло, повтор безопасен. Клиенту send не уходит:
// send показывает вердикт гостя, как прежде, ответ на запрос роя — failed.
var errMessageNotSent = errors.New("the agent refused the message before it was sent")

type sendArgs struct {
	File, Photo       *string
	To                string `json:"to"`
	Message           string `json:"message"`
	WaitSeconds       int    `json:"wait_seconds"`
	ArtifactVersionID string `json:"artifact_version_id"`
}

func (s *Server) sendOperatorCommand(ctx context.Context, userID, swarmID string, inv command.Invocation) (command.Result, error) {
	rejected := command.Result{Outcome: command.DeliveryRejected}
	allowed, err := s.app.Can(ctx, userID, app.ActionManageSwarm, app.SwarmRes(swarmID))
	if err != nil {
		return rejected, err
	}
	if !allowed {
		return rejected, app.ErrNotAllowed
	}
	var args sendArgs
	if json.Unmarshal(inv.Arguments, &args) != nil {
		return rejected, command.Refuse(nil, "send needs to and message; nothing was sent")
	}
	if args.File != nil || args.Photo != nil {
		return rejected, command.Refuse(nil, "attachments must be sent from inside the agent; nothing was sent")
	}
	if args.ArtifactVersionID != "" {
		return rejected, command.Refuse(nil, "only agents can attach a version to a notice for the operator; nothing was sent")
	}
	byName := func(ctx context.Context) (store.Agent, error) {
		return s.store.LookupAgent(ctx, swarmID, args.To)
	}
	result, sent, err := s.deliverOperatorMessage(ctx, userID, swarmID, byName, args.Message, args.WaitSeconds)
	if !sent {
		result.Outcome = command.DeliveryRejected
	}
	if errors.Is(err, errMessageNotSent) {
		// send сам не повторяет: оператор видит вердикт гостя.
		return result, nil
	}
	return result, err
}

// operatorMessageBody помечает сообщение оператора и называет адрес ответа:
// send на имя operator уходит владельцу роя.
func operatorMessageBody(message string) string {
	return message + "\n\n[brood] This message is from the human operator of your swarm. To answer, use send with to=\"operator\"."
}

// deliverOperatorMessage — канал оператора к актору роя: им идут send и
// ответ на запрос роя (#210). resolve выбирает адресата: send — по имени,
// ответ — спросившего актора той же инкарнации. Права проверяются до
// доставки и после неё; ошибка resolve — app.ErrNotFound. sent и ошибки —
// как у deliverToActor: отказ гостя до записи — errMessageNotSent.
func (s *Server) deliverOperatorMessage(ctx context.Context, userID, swarmID string, resolve func(context.Context) (store.Agent, error), message string, wait int) (command.Result, bool, error) {
	user, err := s.store.GetUser(ctx, userID)
	if err != nil || user.Disabled {
		return command.Result{}, false, app.ErrNotAllowed
	}
	manager := func(ctx context.Context) error {
		allowed, err := s.app.Can(ctx, userID, app.ActionManageSwarm, app.SwarmRes(swarmID))
		if err != nil || !allowed {
			return app.ErrNotAllowed
		}
		return nil
	}
	return s.deliverToActor(ctx, swarmID, resolve, relay.MessageRequest{From: "operator:" + user.Username, Body: operatorMessageBody(message), WaitSec: wait}, manager)
}

// deliverToActor — общий канал сервера к агенту роя: send и ответ на запрос
// оператора (#210). Адресат — агент этого роя на связи relay; authorize —
// право отправителя, оно проверяется прямо перед отправкой и сразу после
// неё, вместе с неизменной инкарнацией адресата. sent сообщает, ушло ли
// сообщение в канал: при sent=false эффекта у агента нет, при sent=true с
// ошибкой исход неизвестен. Ответ гостя notSent — sent=false и
// errMessageNotSent с его вердиктом в Text, если права и адресат за время
// вызова не изменились.
// To заполняется именем адресата.
func (s *Server) deliverToActor(ctx context.Context, swarmID string, resolve func(context.Context) (store.Agent, error), msg relay.MessageRequest, authorize func(context.Context) error) (command.Result, bool, error) {
	sw, err := s.store.GetSwarm(ctx, swarmID)
	if err != nil {
		return command.Result{}, false, app.ErrNotFound
	}
	target, err := resolve(ctx)
	if err != nil || target.SwarmID != sw.ID {
		return command.Result{}, false, app.ErrNotFound
	}
	if s.provider.hub == nil || !s.provider.hub.Connected(target.UID, target.Incarnation) || s.provider.deliverMessage == nil {
		return command.Result{}, false, errRecipientOffline
	}
	if err := authorize(ctx); err != nil {
		return command.Result{}, false, err
	}
	msg.To = target.Name
	actors, _ := ctx.Value(actorMessageScopeKey{}).([]string)
	actors = append(append([]string(nil), actors...), target.UID)
	ctx = context.WithValue(ctx, messageSubmissionKey{}, messageSubmission{actors: actors, authorize: authorize})
	response, err := s.provider.deliverMessage(ctx, target.UID, target.Incarnation, msg)
	result := messageResult(response, err)
	unsent := result.Outcome == command.DeliveryRejected
	authErr := authorize(ctx)
	current, targetErr := s.store.GetAgent(ctx, target.UID)
	if authErr != nil || targetErr != nil || current.Incarnation != target.Incarnation {
		return command.Result{Outcome: command.DeliveryUnknown}, !unsent, app.ErrNotAllowed
	}
	if unsent {
		return result, false, errMessageNotSent
	}
	if err != nil {
		return result, true, errDeliveryUnconfirmed
	}
	return result, true, nil
}

// Потеря ответа не доказывает отказ. Не выдаём ошибку транспорта за вердикт гостя.
func messageResult(response relay.MessageResponse, err error) command.Result {
	if err != nil {
		return command.Result{Outcome: command.DeliveryUnknown, Text: errDeliveryUnconfirmed.Error()}
	}
	return command.Result{Text: response.Verdict, Outcome: string(response.Delivery())}
}
