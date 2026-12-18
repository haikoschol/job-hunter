package config

import (
	"errors"
	"net"
	"os"
	"strconv"
)

type WebConfig struct {
	Config
	HTTPAddr string
}

func LoadWeb() (WebConfig, error) {
	address := "127.0.0.1:8080"
	if value, ok := os.LookupEnv("HTTP_ADDR"); ok {
		address = value
	}
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return WebConfig{}, errors.New("HTTP_ADDR must be a host:port address")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return WebConfig{}, errors.New("HTTP_ADDR must contain a port between 1 and 65535")
	}
	cfg, err := Load()
	if err != nil {
		return WebConfig{}, err
	}
	return WebConfig{Config: cfg, HTTPAddr: address}, nil
}
