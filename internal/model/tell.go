package model

import (
	"strings"
	"sync"

	"github.com/FadoDB/fadodb/internal/formula"
)

// The six actions that tell people what waits for them (ADR-0118). The
// engine brings their definitions to every database, as it brings
// http.call, so that a class which names one is the same class in a
// sandbox, on a server and in a program of somebody's own. What carries
// one out is a Go function of the host program, given to Open under the
// action's name; fadodb serve gives its own (package fado/notify).

// The channels a person is told on, in the order a message that a person
// turned off looks for the next one (ADR-0118, item 9).
const (
	ChannelPush  = "push"
	ChannelTeams = "teams"
	ChannelSlack = "slack"
	ChannelChat  = "chat"
	ChannelMail  = "mail"
	ChannelSMS   = "sms"
)

// TellNamespace is the namespace of the six: the engine's.
const TellNamespace = "notify"

// Channels lists the six channels, in the order of item 9.
func Channels() []string {
	return []string{ChannelPush, ChannelTeams, ChannelSlack, ChannelChat, ChannelMail, ChannelSMS}
}

// TellAction is the name of the action that tells people on a channel.
func TellAction(channel string) string { return TellNamespace + "." + channel }

// TellChannel answers the channel of one of the six by the action's
// name, and whether the name is one of them.
func TellChannel(action string) (string, bool) {
	ns, verb, ok := strings.Cut(action, ".")
	if !ok || !strings.EqualFold(ns, TellNamespace) {
		return "", false
	}
	for _, c := range Channels() {
		if strings.EqualFold(verb, c) {
			return c, true
		}
	}
	return "", false
}

// The names of what every one of the six takes and answers.
const (
	TellUsers  = "users"
	TellGroups = "groups"
	TellSent   = "sent"
	TellMissed = "missed"
)

// TellSpecs are the definitions of the six, in the order a catalogue
// lists them.
func TellSpecs() []*ActionSpec { return tellSpecs() }

var tellSpecs = sync.OnceValue(func() []*ActionSpec {
	text, js, number := formula.Scalar(formula.KindText), formula.Scalar(formula.KindJSON), formula.Scalar(formula.KindNumber)
	whom := []Param{
		{Name: TellUsers, Type: js, Description: "The people to tell: a list, each element a formula that answers a user's id, or a list of ids. At least one of users and groups is given."},
		{Name: TellGroups, Type: js, Description: "The groups to tell, every member of each: a list, each element a formula that answers a group's name, or a list of names."},
	}
	returns := []Param{
		{Name: TellSent, Type: number, Description: "How many people were reached."},
		{Name: TellMissed, Type: text, Description: "The people reached on no channel, each with why, such as \"jan: no phone; piotr: no address\"; blank when everybody was reached."},
	}
	message := Param{Name: "message", Type: text, Required: true, Description: "What the message says. The link that opens the document is added to it."}
	spec := func(channel, label, does string, parts ...Param) *ActionSpec {
		return &ActionSpec{Name: TellAction(channel), Version: 1, Label: label, Description: does,
			Params: append(append([]Param(nil), whom...), parts...), Returns: returns, tells: true}
	}
	return []*ActionSpec{
		spec(ChannelMail, "Send mail", "Sends a mail to each person named, and to whoever acts for them, at the e-mail of their record.",
			Param{Name: "subject", Type: text, Required: true, Description: "The subject of the mail."},
			Param{Name: "body", Type: text, Description: "The text of the mail. The link that opens the document is added under it."}),
		spec(ChannelSMS, "Send SMS", "Sends a text message to each person named, and to whoever acts for them, at the mobile number of their record.", message),
		spec(ChannelSlack, "Send Slack", "Sends a direct message in Slack to each person named, and to whoever acts for them.", message),
		spec(ChannelTeams, "Send Teams", "Sends a direct message in Teams to each person named, and to whoever acts for them.", message),
		spec(ChannelChat, "Send Google Chat", "Sends a direct message in Google Chat to each person named, and to whoever acts for them.", message),
		spec(ChannelPush, "Send to the phone", "Sends a message to every phone each person named has added, and to the phones of whoever acts for them. A tap opens the document.",
			Param{Name: "title", Type: text, Required: true, Description: "The first line of the message, in bold on most phones."},
			message),
	}
})

// tellSpec is the definition of one of the six by the action's name, or
// nil.
func tellSpec(action string) *ActionSpec {
	channel, ok := TellChannel(action)
	if !ok {
		return nil
	}
	for _, spec := range tellSpecs() {
		if spec.Name == TellAction(channel) {
			return spec
		}
	}
	return nil
}
