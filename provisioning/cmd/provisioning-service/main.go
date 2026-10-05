// Copyright 2022-2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/veraison/services/auth"
	"github.com/veraison/services/config"
	"github.com/veraison/services/log"
	"github.com/veraison/services/proto"
	"github.com/veraison/services/provisioning/api"
	"github.com/veraison/services/provisioning/provisioner"
	"github.com/veraison/services/vtsclient"
	"google.golang.org/protobuf/types/known/emptypb"
)

var (
	DefaultListenAddr = "localhost:9443"
)

type cfg struct {
	ListenAddr       string `mapstructure:"listen-addr" valid:"dialstring"`
	Protocol         string `mapstructure:"protocol" valid:"in(http|https)"`
	Cert             string `mapstructure:"cert" config:"zerodefault"`
	CertKey          string `mapstructure:"cert-key" config:"zerodefault"`
	DiscoveryMaxAge  string `mapstructure:"discovery-max-age" config:"zerodefault"`
	MaxPayloadSize   string `mapstructure:"max-payload-size"`
	ActivateOnSubmit bool   `mapstructure:"activate-on-submit"`
}

func (o cfg) Validate() error {
	if o.Protocol == "https" && (o.Cert == "" || o.CertKey == "") {
		return errors.New(`both cert and cert-key must be specified when protocol is "https"`)
	}

	// Note: we don't validate discovery-max-age here because it is optional and
	// has a default value, and the parsing of it is handled in the handler
	// where we can log a warning if it's invalid and fall back to the default
	// value.

	return nil
}

func main() {
	config.CmdLine()

	v, err := config.ReadRawConfig(*config.File, false)
	if err != nil {
		log.Fatalf("Could not read config sources: %v", err)
	}

	cfg := cfg{
		ListenAddr:       DefaultListenAddr,
		Protocol:         "https",
		MaxPayloadSize:   "1MB",
		ActivateOnSubmit: true,
	}

	subs, err := config.GetSubs(v, "provisioning", "vts", "*logging", "*auth")
	if err != nil {
		log.Fatal(err)
	}

	classifiers := map[string]interface{}{"service": "provisioning"}
	if err := log.Init(subs["logging"], classifiers); err != nil {
		log.Fatalf("could not configure logging: %v", err)
	}
	log.InitGinWriter() // route gin output to our logger.

	log.Infow("Initializing Provisioning Service", "version", config.Version)

	loader := config.NewLoader(&cfg)
	if err = loader.LoadFromViper(subs["provisioning"]); err != nil {
		log.Fatalf("Could not load config: %v", err)
	}

	maxPayloadSize, err := config.ParseBytesSize(cfg.MaxPayloadSize)
	if err != nil {
		log.Fatalf("Could not parse max-payload-size: %v", err)
	}

	log.Infof("activate endorsements on submission: %v", cfg.ActivateOnSubmit)

	log.Info("initializing VTS client")
	vtsClient := vtsclient.NewGRPC()
	if err := vtsClient.Init(subs["vts"], cfg.Cert, cfg.CertKey); err != nil {
		log.Fatalf("Could not initilize VTS client: %v", err)
	}

	vtsState, err := vtsClient.GetServiceState(context.TODO(), &emptypb.Empty{})
	if err == nil {
		if vtsState.Status == proto.ServiceStatus_SERVICE_STATUS_READY {
			log.Infow("vts connection established", "server-version",
				vtsState.ServerVersion)
		} else {
			log.Warnw("VTS server not ready. If you do not expect the server to be running yet, this is probably OK, otherwise it may indicate an issue with your vts.server-addr in your settings", // nolint:lll
				"server-state", vtsState.Status.String())
		}
	} else {
		log.Warnw("Could not connect to VTS server. If you do not expect the server to be running yet, this is probably OK, otherwise it may indicate an issue with your vts.server-addr in your settings", // nolint:lll
			"error", err)
	}

	log.Info("initializing provisioner")
	provisionerObj := provisioner.New(vtsClient)

	log.Infow("initializing provisioning API service", "address", cfg.ListenAddr)
	authorizer, err := auth.NewAuthorizer(subs["auth"], log.Named("auth"))
	if err != nil {
		log.Fatalf("could not init authorizer: %v", err)
	}
	defer func() {
		err := authorizer.Close()
		if err != nil {
			log.Errorf("Could not close authorizer: %v", err)
		}
	}()

	apiHandler := api.NewHandler(provisionerObj, log.Named("api"), cfg.DiscoveryMaxAge, maxPayloadSize, cfg.ActivateOnSubmit)

	if cfg.Protocol == "https" {
		go apiServerTLS(apiHandler, authorizer, cfg.ListenAddr, cfg.Cert, cfg.CertKey)
	} else {
		go apiServer(apiHandler, authorizer, cfg.ListenAddr)
	}

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan bool, 1)
	go terminator(sigs, done)
	<-done
	log.Info("bye!")
}

func terminator(
	sigs chan os.Signal,
	done chan bool,
) {
	sig := <-sigs

	log.Info(sig, "received, exiting")

	done <- true
}

func apiServer(apiHandler api.IHandler, authorizer auth.IAuthorizer, listenAddr string) {
	log.Infow("initializing provisioning API HTTP service", "address", listenAddr)

	if err := api.NewRouter(apiHandler, authorizer).Run(listenAddr); err != nil {
		log.Fatalf("Gin engine failed: %v", err)
	}
}

func apiServerTLS(
	apiHandler api.IHandler,
	authorizer auth.IAuthorizer,
	listenAddr, certFile, keyFile string,
) {
	log.Infow("initializing provisioning API HTTPS service", "address", listenAddr)

	err := api.NewRouter(apiHandler, authorizer).RunTLS(listenAddr, certFile, keyFile)
	if err != nil {
		log.Fatalf("Gin engine failed: %v", err)
	}
}
