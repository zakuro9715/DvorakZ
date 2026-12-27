package tui

import "charm.land/lipgloss/v2"

type uiStyles struct {
	title            lipgloss.Style
	button           lipgloss.Style
	buttonPrimary    lipgloss.Style
	buttonHover      lipgloss.Style
	buttonActive     lipgloss.Style
	panel            lipgloss.Style
	panelFocused     lipgloss.Style
	panelTitle       lipgloss.Style
	tagNeutral       lipgloss.Style
	badge            lipgloss.Style
	badgeGreen       lipgloss.Style
	badgeBlue        lipgloss.Style
	badgeWarn        lipgloss.Style
	badgeErr         lipgloss.Style
	errorText        lipgloss.Style
	hint             lipgloss.Style
	caret            lipgloss.Style
	logIn            lipgloss.Style
	logOut           lipgloss.Style
	logPass          lipgloss.Style
	logCtrl          lipgloss.Style
	keyDefault       lipgloss.Style
	keyRemap         lipgloss.Style
	keyLayer         lipgloss.Style
	keyAction        lipgloss.Style
	keyPhysical      lipgloss.Style
	keyOutput        lipgloss.Style
	keyBoth          lipgloss.Style
	keyLatched       lipgloss.Style
	keyLatchedOutput lipgloss.Style
}

func newUIStyles() uiStyles {
	return uiStyles{
		title:            lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39")),
		button:           lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240")).Padding(0, 1),
		buttonPrimary:    lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("39")).Foreground(lipgloss.Color("39")).Bold(true).Padding(0, 1),
		buttonHover:      lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("75")).Foreground(lipgloss.Color("255")).Padding(0, 1),
		buttonActive:     lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("42")).Background(lipgloss.Color("39")).Foreground(lipgloss.Color("0")).Bold(true).Padding(0, 1),
		panel:            lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("238")).Padding(0, 1),
		panelFocused:     lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("39")).Padding(0, 1),
		panelTitle:       lipgloss.NewStyle().Bold(true),
		tagNeutral:       lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Bold(true),
		badge:            lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(lipgloss.Color("250")).Padding(0, 1),
		badgeGreen:       lipgloss.NewStyle().Background(lipgloss.Color("22")).Foreground(lipgloss.Color("120")).Padding(0, 1),
		badgeBlue:        lipgloss.NewStyle().Background(lipgloss.Color("24")).Foreground(lipgloss.Color("159")).Padding(0, 1),
		badgeWarn:        lipgloss.NewStyle().Background(lipgloss.Color("172")).Foreground(lipgloss.Color("0")).Bold(true).Padding(0, 1),
		badgeErr:         lipgloss.NewStyle().Background(lipgloss.Color("160")).Foreground(lipgloss.Color("255")).Bold(true).Padding(0, 1),
		errorText:        lipgloss.NewStyle().Foreground(lipgloss.Color("196")),
		hint:             lipgloss.NewStyle().Foreground(lipgloss.Color("244")),
		caret:            lipgloss.NewStyle().Background(lipgloss.Color("39")).Foreground(lipgloss.Color("0")),
		logIn:            lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true),
		logOut:           lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Bold(true),
		logPass:          lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Bold(true),
		logCtrl:          lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true),
		keyDefault:       lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("239")),
		keyRemap:         lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("39")).Foreground(lipgloss.Color("117")),
		keyLayer:         lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("35")).Foreground(lipgloss.Color("78")),
		keyAction:        lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("178")).Foreground(lipgloss.Color("221")),
		keyPhysical:      lipgloss.NewStyle().Border(lipgloss.ThickBorder()).BorderForeground(lipgloss.Color("33")).Bold(true),
		keyOutput:        lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("42")).Background(lipgloss.Color("22")).Foreground(lipgloss.Color("156")),
		keyBoth:          lipgloss.NewStyle().Border(lipgloss.ThickBorder()).BorderForeground(lipgloss.Color("42")).Background(lipgloss.Color("22")).Foreground(lipgloss.Color("156")).Bold(true),
		keyLatched:       lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForeground(lipgloss.Color("214")).Foreground(lipgloss.Color("220")),
		keyLatchedOutput: lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForeground(lipgloss.Color("214")).Background(lipgloss.Color("22")).Foreground(lipgloss.Color("156")).Bold(true),
	}
}
