package selfupdate

import (
	"context"
	"errors"
	"io"
)

var unavailable = errors.New("Linux self-update is not available yet")

func Start(context.Context, string, string, io.Writer) error         { return unavailable }
func Apply(string, io.Writer) error                                  { return unavailable }
func Check(context.Context, string) (Offer, error)                   { return Offer{}, unavailable }
func InstallAndRestart(context.Context, string, string, Offer) error { return unavailable }
