package tinyuzgo

import "errors"

var (
	ErrInvalidArgument = errors.New("invalid argument")
	ErrInvalidConfig   = errors.New("invalid compression config")
)
