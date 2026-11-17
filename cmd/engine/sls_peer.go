// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine sls) Второй исполнитель в том же контейнере – бинарь чата рядом с бинарём check serve
// (ENGINE_SLS_PEER): образ собирает sync.sh харнеса из бинарей обоих потребителей, а пакеты конфигураций в нём – одни
// на оба (два контейнера с одними и теми же пакетами занимали квоту образов облака дважды, 11.11). POST /brief – ему:
// процесс запускается при первом /brief экземпляра (ENGINE_SLS_EXT=0 – без base.Ext, как чат; свой диск
// $ENGINE_HOME/peer) и живёт с экземпляром, вышел – запускается снова. Метку сборки сверяет он сам (slsSameBuild): чат
// на другой сборке – 409, прогон в чате.
package main

import (
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
)

// slsPeer – исполнитель чата рядом: бинарь bin, диск home, порт port на 127.0.0.1.
type slsPeer struct {
	bin, home, port string
	wait            time.Duration // запуск – до ответа /health

	mu    sync.Mutex
	cmd   *exec.Cmd
	done  chan struct{} // закрыт – процесс вышел; nil – не запускался
	proxy *httputil.ReverseProxy
}

func newSlsPeer(bin, home, port string) *slsPeer {
	p := &slsPeer{bin: bin, home: home, port: port, wait: 30 * time.Second}
	p.proxy = httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: "127.0.0.1:" + port})
	p.proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Printf("engine sls: исполнитель чата не ответил: %v", err)
		checkReply(w, http.StatusBadGateway, canon.O("error", "engine sls: исполнитель чата не ответил: "+err.Error()))
	}
	return p
}

// start – процесс запущен и отвечает /health.
func (p *slsPeer) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done != nil {
		select {
		case <-p.done:
		default:
			return nil
		}
	}
	if err := os.MkdirAll(p.home, 0o750); err != nil {
		return err
	}
	cmd := exec.Command(p.bin, "sls", "serve")
	cmd.Env = append(os.Environ(), "PORT="+p.port, "ENGINE_SLS_EXT=0", "ENGINE_HOME="+p.home, "ENGINE_SLS_PEER=",
		"GOMEMLIMIT="+envOr("ENGINE_SLS_PEER_GOMEMLIMIT", "2000MiB"))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		err := cmd.Wait()
		log.Printf("engine sls: исполнитель чата вышел: %v", err)
		close(done)
	}()
	p.cmd, p.done = cmd, done
	client := &http.Client{Timeout: 2 * time.Second}
	for t0 := time.Now(); time.Since(t0) < p.wait; time.Sleep(50 * time.Millisecond) {
		select {
		case <-done:
			return fmt.Errorf("исполнитель чата вышел при запуске")
		default:
		}
		if r, err := client.Get("http://127.0.0.1:" + p.port + "/health"); err == nil {
			r.Body.Close()
			if r.StatusCode == http.StatusOK {
				log.Printf("engine sls: исполнитель чата %s запущен за %.1f с", p.bin, time.Since(t0).Seconds())
				return nil
			}
		}
	}
	_ = cmd.Process.Kill()
	return fmt.Errorf("исполнитель чата не ответил за %s", p.wait)
}

// stop – остановить процесс (тесты).
func (p *slsPeer) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil {
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

// serve – запрос исполнителю чата.
func (p *slsPeer) serve(w http.ResponseWriter, r *http.Request) {
	if err := p.start(); err != nil {
		log.Printf("engine sls: исполнитель чата не запущен: %v", err)
		checkReply(w, http.StatusServiceUnavailable, canon.O("error", "engine sls: исполнитель чата не запущен: "+
			err.Error()))
		return
	}
	p.proxy.ServeHTTP(w, r)
}
