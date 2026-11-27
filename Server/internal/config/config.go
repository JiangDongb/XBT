package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// PeriodConfig 一节课的时间段, Start/End 形如 "08:30"
type PeriodConfig struct {
	Name  string `yaml:"name"`
	Start string `yaml:"start"`
	End   string `yaml:"end"`
}

// AutoSignConfig 自动签到: 在课表时间窗内每 IntervalSeconds 秒扫描一次已选课程
type AutoSignConfig struct {
	Enabled          bool           `yaml:"enabled"`
	IntervalSeconds  int            `yaml:"interval_seconds"`
	Days             []int          `yaml:"days"`               // 1=周一 ... 7=周日
	StartLeadMinutes int            `yaml:"start_lead_minutes"` // 上课前多少分钟开始扫"签到"
	StartLagMinutes  int            `yaml:"start_lag_minutes"`  // 上课后多少分钟内仍扫
	EndLeadMinutes   int            `yaml:"end_lead_minutes"`   // 下课前多少分钟开始扫"签退"
	EndLagMinutes    int            `yaml:"end_lag_minutes"`
	Periods          []PeriodConfig `yaml:"periods"`
}

type Config struct {
	AppEnv            string         `yaml:"app_env"`
	HTTPAddr          string         `yaml:"http_addr"`
	JWTSecret         string         `yaml:"jwt_secret"`
	CredentialSecret  string         `yaml:"credential_secret"`
	AllowInsecureTLS  bool           `yaml:"allow_insecure_tls"`
	ChaoxingAESKey    string         `yaml:"chaoxing_aes_key"`
	ChaoxingUserAgent string         `yaml:"chaoxing_user_agent"`
	ActivityListLimit int            `yaml:"activity_list_limit"`
	PostgresDSN       string         `yaml:"postgres_dsn"`
	AutoSign          AutoSignConfig `yaml:"auto_sign"`
}

// DefaultPeriods 默认课表(与部署时使用的课表一致)
func DefaultPeriods() []PeriodConfig {
	return []PeriodConfig{
		{Name: "第1节", Start: "08:30", End: "10:00"},
		{Name: "第2节", Start: "10:15", End: "11:45"},
		{Name: "第3节", Start: "13:30", End: "15:00"},
		{Name: "第4节", Start: "15:15", End: "16:45"},
		{Name: "第5节", Start: "18:30", End: "20:00"},
	}
}

func (a *AutoSignConfig) applyDefaults() {
	if a.IntervalSeconds <= 0 {
		a.IntervalSeconds = 30
	}
	if a.Days == nil {
		a.Days = []int{1, 2, 3, 4, 5}
	}
	if a.StartLeadMinutes <= 0 {
		a.StartLeadMinutes = 5
	}
	if a.StartLagMinutes <= 0 {
		a.StartLagMinutes = 10
	}
	if a.EndLeadMinutes <= 0 {
		a.EndLeadMinutes = 5
	}
	if a.EndLagMinutes <= 0 {
		a.EndLagMinutes = 10
	}
	if len(a.Periods) == 0 {
		a.Periods = DefaultPeriods()
	}
}

func Load() Config {
	cfg := Config{}

	raw, err := os.ReadFile("config.yaml")
	if err != nil {
		panic(fmt.Errorf("read config.yaml failed: %w", err))
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		panic(fmt.Errorf("parse config.yaml failed: %w", err))
	}

	if cfg.ActivityListLimit <= 0 {
		cfg.ActivityListLimit = 5
	}
	cfg.AutoSign.applyDefaults()
	return cfg
}

func (c Config) MaskedDSN() string {
	return fmt.Sprintf("%s ...", c.PostgresDSN[:min(len(c.PostgresDSN), 24)])
}
