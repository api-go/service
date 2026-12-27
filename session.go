package service

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/api-go/cast"
	"github.com/api-go/jsmod"
	"github.com/api-go/log"
	"github.com/api-go/redis"
)

// Session 会话对象
type Session struct {
	loadErr   error
	once      sync.Once
	logger    *log.Logger
	redisName string
	timeout   int

	id            string
	conn          *redis.Redis
	data          map[string]any
	funcAuthCache map[string]bool
	lock          sync.RWMutex
}

var (
	memorySessionData     = map[string]map[string]any{}
	memorySessionDataLock = sync.RWMutex{}
	lastSessionClearTime  int64
)

// NewSession 创建或加载会话
func NewSession(id string, logger *log.Logger) *Session {
	s := requestSession(id, logger, Config)
	s.ensureLoaded()
	return s
}

func requestSession(id string, logger *log.Logger, config *ServiceConfig) *Session {
	timeout := config.SessionTimeout
	if timeout <= 0 {
		timeout = 3600
	}
	return &Session{id: id, logger: logger, redisName: config.SessionRedis, timeout: timeout}
}

func (s *Session) ensureLoaded() {
	s.once.Do(func() {
		s.data = map[string]any{}
		s.funcAuthCache = map[string]bool{}
		if s.id == "" {
			return
		}
		if s.redisName != "" {
			s.conn = redis.GetRedis(s.redisName, s.logger)
			data := map[string]any{}
			result := s.conn.GET("SESS_" + s.id)
			if result.Error != nil {
				s.loadErr = result.Error
				return
			}
			if len(result.Bytes()) == 0 {
				return
			}
			if s.loadErr = result.To(&data); s.loadErr == nil && data != nil {
				s.data = data
				_ = s.conn.EXPIRE("SESS_"+s.id, s.timeout)
			}
			return
		}
		memorySessionDataLock.RLock()
		defer memorySessionDataLock.RUnlock()
		d := memorySessionData[s.id]
		if saved, ok := d["_time"].(int64); ok && time.Now().Unix()-saved >= int64(s.timeout) {
			return
		}
		for k, v := range d {
			s.data[k] = v
		}
	})
}

// Set 设置会话数据
func (s *Session) Set(key string, value any) {
	s.ensureLoaded()
	s.lock.Lock()
	defer s.lock.Unlock()
	s.data[key] = value
}

// Get 获取会话数据
func (s *Session) Get(key string) any {
	s.ensureLoaded()
	s.lock.RLock()
	defer s.lock.RUnlock()
	return s.data[key]
}

// Load 批量读取会话数据，keys 为空时返回全部数据
func (s *Session) Load(keys []string) map[string]any {
	s.ensureLoaded()
	s.lock.RLock()
	defer s.lock.RUnlock()

	if len(keys) == 0 {
		result := make(map[string]any, len(s.data))
		for k, v := range s.data {
			result[k] = v
		}
		return result
	}

	result := make(map[string]any, len(keys))
	for _, key := range keys {
		if v, ok := s.data[key]; ok {
			result[key] = v
		}
	}
	return result
}

// Remove 移除会话数据，支持传入多个 key
func (s *Session) Remove(keys ...string) {
	s.ensureLoaded()
	s.lock.Lock()
	defer s.lock.Unlock()
	for _, key := range keys {
		delete(s.data, key)
	}
}

// SetAuthLevel 设置鉴权级别
func (s *Session) SetAuthLevel(level int) {
	s.Set("_authLevel", level)
}

// GetAuthLevel 获取当前鉴权级别
func (s *Session) GetAuthLevel() int {
	return cast.Int(s.Get("_authLevel"))
}

// Save 保存会话数据，可选传入 map 用于批量设置后保存
func (s *Session) Save(args ...map[string]any) error {
	if s.id == "" {
		return errors.New("session disabled or missing ID")
	}
	s.ensureLoaded()
	s.lock.Lock()
	defer s.lock.Unlock()

	if s.loadErr != nil {
		return s.loadErr
	}
	if len(args) > 0 && args[0] != nil {
		for k, v := range args[0] {
			s.data[k] = v
		}
	}

	timeout := s.timeout

	if s.conn == nil {
		now := time.Now().Unix()
		s.data["_time"] = now

		// 复制一份数据存储，防止外部修改
		saveData := make(map[string]any)
		for k, v := range s.data {
			saveData[k] = v
		}

		memorySessionDataLock.Lock()
		memorySessionData[s.id] = saveData

		clearTimeDiff := now - lastSessionClearTime
		if clearTimeDiff > 60 {
			lastSessionClearTime = now
		}
		memorySessionDataLock.Unlock()

		if clearTimeDiff > 60 {
			go clearMemorySession(int64(timeout))
		}
		return nil
	} else {
		if !s.conn.SETEX("SESS_"+s.id, timeout, s.data) {
			return jsmod.MakeError(errors.New("redis save failed"))
		}
		return nil
	}
}

func clearMemorySession(timeout int64) {
	memorySessionDataLock.Lock()
	defer memorySessionDataLock.Unlock()
	now := time.Now().Unix()
	for id, data := range memorySessionData {
		if t, ok := data["_time"].(int64); ok {
			if now-t > timeout {
				delete(memorySessionData, id)
			}
		}
	}
}

// AuthFuncs 检查权限
func (s *Session) AuthFuncs(needFuncs ...string) bool {
	s.ensureLoaded()
	if len(needFuncs) == 0 {
		return true
	}

	s.lock.RLock()
	cacheKey := strings.Join(needFuncs, "; ")
	if res, ok := s.funcAuthCache[cacheKey]; ok {
		s.lock.RUnlock()
		return res
	}
	s.lock.RUnlock()

	userFuncs, _ := cast.ToSlice[string](s.Get("funcs"))
	isOk := false

	// 超级管理员判断
	for _, uf := range userFuncs {
		if uf == "system.superAdmin." || strings.HasPrefix(uf, "system.superAdmin.") {
			isOk = true
			break
		}
	}

	if !isOk && len(userFuncs) > 0 {
		requiredAuthTotal := 0
		for _, nf := range needFuncs {
			if strings.HasPrefix(nf, "&") {
				requiredAuthTotal++
			}
		}

		normalAuthOk := 0
		requiredAuthOk := 0

		for _, nf := range needFuncs {
			isRequired := false
			matchFunc := nf
			if strings.HasPrefix(nf, "&") {
				isRequired = true
				matchFunc = nf[1:]
			}

			for _, uf := range userFuncs {
				if strings.HasPrefix(uf, matchFunc) {
					if isRequired {
						requiredAuthOk++
					} else {
						normalAuthOk++
					}
					break
				}
			}

			// 如果是非必需权限命中，或者必需权限已全部命中且至少命中了一个非必需权限（如果有）
			if (normalAuthOk > 0 || requiredAuthTotal == len(needFuncs)) && requiredAuthOk == requiredAuthTotal {
				isOk = true
				break
			}
		}
	}

	s.lock.Lock()
	s.funcAuthCache[cacheKey] = isOk
	s.lock.Unlock()
	return isOk
}
