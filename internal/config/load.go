package config

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/knadh/koanf/maps"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/posflag"
	"github.com/knadh/koanf/providers/structs"
	"github.com/knadh/koanf/v2"
	"github.com/spf13/pflag"
)

const (
	EnvPrefix = "PIMODASH_"

	FlagListen   = "listen"
	FlagDriver   = "driver"
	FlagModel    = "model"
	FlagLogLevel = "log-level"

	tag          = "koanf"
	delimiter    = "."
	envDelimiter = "__"
)

var flagKeys = map[string]string{
	FlagListen:   "server.listen",
	FlagDriver:   "display.driver",
	FlagModel:    "display.model",
	FlagLogLevel: "log.level",
}

func Load(path string, flags *pflag.FlagSet, environ []string) (Config, error) {
	k := koanf.New(delimiter)
	if err := k.Load(structs.Provider(Default(), tag), nil); err != nil {
		return Config{}, fmt.Errorf("config: load defaults: %w", err)
	}
	settings := k.Keys()
	if path != "" {
		if err := k.Load(file.Provider(path), yaml.Parser(), koanf.WithMergeFunc(mergeSetValues)); err != nil {
			return Config{}, fmt.Errorf("config: load %s: %w", path, err)
		}
	}
	if err := checkEnvironment(settings, environ); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	environment := env.Provider(delimiter, env.Opt{
		Prefix:        EnvPrefix,
		TransformFunc: environmentKey,
		EnvironFunc:   func() []string { return environ },
	})
	if err := k.Load(environment, nil); err != nil {
		return Config{}, fmt.Errorf("config: load environment: %w", err)
	}
	if err := k.Load(posflag.ProviderWithFlag(flags, delimiter, k, flagValue(flags)), nil); err != nil {
		return Config{}, fmt.Errorf("config: load flags: %w", err)
	}

	var cfg Config
	decoder := &mapstructure.DecoderConfig{
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			mapstructure.DecodeHookFuncType(decodeDuration),
			mapstructure.StringToBasicTypeHookFunc(),
			mapstructure.DecodeHookFuncType(decodeWholeNumber),
		),
		ErrorUnused: true,
	}
	if err := k.UnmarshalWithConf("", &cfg, koanf.UnmarshalConf{Tag: tag, DecoderConfig: decoder}); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

func mergeSetValues(src, dest map[string]any) error {
	dropNulls(src)
	maps.Merge(src, dest)
	return nil
}

func dropNulls(section map[string]any) {
	for key, value := range section {
		switch v := value.(type) {
		case nil:
			delete(section, key)
		case map[string]any:
			dropNulls(v)
		}
	}
}

func checkEnvironment(settings, environ []string) error {
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(name, EnvPrefix) {
			continue
		}
		if key, _ := environmentKey(name, ""); !slices.Contains(settings, key) {
			return fmt.Errorf("environment variable %s does not name a setting; %sDISPLAY__MODEL sets display.model, for example", name, EnvPrefix)
		}
	}
	return nil
}

func environmentKey(name, value string) (string, any) {
	key := strings.ToLower(strings.TrimPrefix(name, EnvPrefix))
	return strings.ReplaceAll(key, envDelimiter, delimiter), value
}

func flagValue(flags *pflag.FlagSet) func(*pflag.Flag) (string, any) {
	return func(f *pflag.Flag) (string, any) {
		key, ok := flagKeys[f.Name]
		if !ok {
			return "", nil
		}
		return key, posflag.FlagVal(flags, f)
	}
}

func decodeDuration(from, to reflect.Type, data any) (any, error) {
	if to != reflect.TypeFor[time.Duration]() || from == to {
		return data, nil
	}
	text, ok := data.(string)
	if !ok {
		return nil, fmt.Errorf("duration %v needs a unit, for example 30s", data)
	}
	d, err := time.ParseDuration(text)
	if err != nil {
		return nil, fmt.Errorf("duration %q: %w", text, err)
	}
	return d, nil
}

func decodeWholeNumber(from, to reflect.Type, data any) (any, error) {
	if from == to || to.Kind() < reflect.Int || to.Kind() > reflect.Int64 {
		return data, nil
	}
	var n int64
	switch value := reflect.ValueOf(data); {
	case value.CanInt():
		n = value.Int()
	case value.CanUint():
		if value.Uint() > math.MaxInt64 {
			return nil, fmt.Errorf("%d is too large", value.Uint())
		}
		n = int64(value.Uint())
	case value.CanFloat():
		f := value.Float()
		if f != math.Trunc(f) || math.Abs(f) >= 1<<63 {
			return nil, fmt.Errorf("%v is not a whole number", data)
		}
		n = int64(f)
	default:
		return data, nil
	}
	if reflect.Zero(to).OverflowInt(n) {
		return nil, fmt.Errorf("%d does not fit a %d-bit number", n, to.Bits())
	}
	return n, nil
}
