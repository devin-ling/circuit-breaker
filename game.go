package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Circuit Breaker States
type State int

const (
	StateClosed State = iota
	StateOpen
	StateHalfOpen
)

func (s State) String() string {
	return [...]string{"CLOSED", "OPEN", "HALF-OPEN"}[s]
}

func (s State) Color() string {
	return [...]string{"\033[32m", "\033[31m", "\033[33m"}[s] // Green, Red, Yellow
}

// CircuitBreaker implementation
type CircuitBreaker struct {
	maxFailures  int
	timeout      time.Duration
	halfOpenReqs int

	mu                  sync.RWMutex
	state               State
	failures            int
	consecutiveSuccess  int
	openUntil           time.Time
	halfOpenReqCount    int
	totalRequests       int
	totalBlocked        int
	totalSuccesses      int
	totalFailures       int
}

func NewCircuitBreaker(maxFailures int, timeout time.Duration, halfOpenReqs int) *CircuitBreaker {
	return &CircuitBreaker{
		maxFailures:  maxFailures,
		timeout:      timeout,
		halfOpenReqs: halfOpenReqs,
		state:        StateClosed,
	}
}

func (cb *CircuitBreaker) Call(willSucceed bool) (success bool, blocked bool) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.totalRequests++

	// Check if should transition from Open to Half-Open
	if cb.state == StateOpen && time.Now().After(cb.openUntil) {
		cb.state = StateHalfOpen
		cb.halfOpenReqCount = 0
		cb.consecutiveSuccess = 0
	}

	// Block if Open
	if cb.state == StateOpen {
		cb.totalBlocked++
		return false, true
	}

	// Limit requests in Half-Open
	if cb.state == StateHalfOpen && cb.halfOpenReqCount >= cb.halfOpenReqs {
		cb.totalBlocked++
		return false, true
	}

	if cb.state == StateHalfOpen {
		cb.halfOpenReqCount++
	}

	// Execute request
	if willSucceed {
		cb.failures = 0
		cb.consecutiveSuccess++
		cb.totalSuccesses++

		// Transition Half-Open -> Closed
		if cb.state == StateHalfOpen && cb.consecutiveSuccess >= cb.halfOpenReqs {
			cb.state = StateClosed
			cb.halfOpenReqCount = 0
		}

		return true, false
	} else {
		cb.failures++
		cb.consecutiveSuccess = 0
		cb.totalFailures++

		// Transition to Open
		if cb.failures >= cb.maxFailures {
			cb.state = StateOpen
			cb.openUntil = time.Now().Add(cb.timeout)
		}

		return false, false
	}
}

func (cb *CircuitBreaker) GetState() State {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	return cb.state
}

func (cb *CircuitBreaker) Stats() (requests, blocked, successes, failures int) {
	cb.mu.RLock()
	defer cb.mu.RUnlock()
	return cb.totalRequests, cb.totalBlocked, cb.totalSuccesses, cb.totalFailures
}

// Service represents a microservice
type Service struct {
	name           string
	health         int // 0-100
	circuitBreaker *CircuitBreaker
	baseFailureRate float64
}

func NewService(name string) *Service {
	return &Service{
		name:            name,
		health:          100,
		baseFailureRate: 0.1,
	}
}

func (s *Service) ProcessRequest(failureRate float64) (success bool, blocked bool) {
	willSucceed := rand.Float64() > failureRate

	if s.circuitBreaker == nil {
		// No circuit breaker - request goes through
		if willSucceed {
			s.health = min(100, s.health+1)
			return true, false
		} else {
			s.health = max(0, s.health-5)
			return false, false
		}
	}

	// With circuit breaker
	success, blocked = s.circuitBreaker.Call(willSucceed)

	if blocked {
		// Circuit breaker blocked - service recovers a bit
		s.health = min(100, s.health+2)
		return false, true
	}

	if success {
		s.health = min(100, s.health+1)
	} else {
		s.health = max(0, s.health-3)
	}

	return success, false
}

// Game state
type Game struct {
	services      []*Service
	score         int
	wave          int
	waveRequests  int
	gameOver      bool
	mu            sync.Mutex
}

func NewGame() *Game {
	return &Game{
		services: []*Service{
			NewService("Payment"),
			NewService("Inventory"),
			NewService("Auth"),
			NewService("Shipping"),
		},
		wave:         1,
		waveRequests: 50,
	}
}

func (g *Game) ProcessWave(failureRate float64) {
	var wg sync.WaitGroup
	
	for i := 0; i < g.waveRequests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			
			// Pick random service
			service := g.services[rand.Intn(len(g.services))]
			success, blocked := service.ProcessRequest(failureRate)
			
			g.mu.Lock()
			if success {
				g.score += 10
			} else if blocked {
				g.score += 2 // Small reward for blocking bad traffic
			} else {
				g.score -= 5 // Penalty for failed request
			}
			g.mu.Unlock()
			
			time.Sleep(time.Millisecond * 10)
		}()
	}
	
	wg.Wait()
}

func clearScreen() {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("cmd", "/c", "cls")
		cmd.Stdout = os.Stdout
		cmd.Run()
	} else {
		cmd := exec.Command("clear")
		cmd.Stdout = os.Stdout
		cmd.Run()
	}
}

func (g *Game) Render() {
	clearScreen()
	
	fmt.Println("\033[1;36m╔════════════════════════════════════════════════════════════════╗")
	fmt.Println("║           🛡️  SYSTEM DEFENDER - Circuit Breaker Game  🛡️        ║")
	fmt.Println("╚════════════════════════════════════════════════════════════════╝\033[0m")
	fmt.Printf("\n📊 Score: %d | 🌊 Wave: %d\n\n", g.score, g.wave)

	fmt.Println("Services Status:")
	fmt.Println(strings.Repeat("─", 64))
	
	for _, svc := range g.services {
		healthBar := renderHealthBar(svc.health)
		cbState := "NO BREAKER"
		cbColor := "\033[37m"
		cbStats := ""
		
		if svc.circuitBreaker != nil {
			state := svc.circuitBreaker.GetState()
			cbState = state.String()
			cbColor = state.Color()
			
			req, blocked, success, failures := svc.circuitBreaker.Stats()
			cbStats = fmt.Sprintf(" | Req:%d ✓:%d ✗:%d 🚫:%d", req, success, failures, blocked)
		}
		
		fmt.Printf("%-12s %s (%3d%%) | %s%-11s\033[0m%s\n", 
			svc.name, healthBar, svc.health, cbColor, cbState, cbStats)
	}
	
	fmt.Println(strings.Repeat("─", 64))
	fmt.Println("\n💡 Tips:")
	fmt.Println("  • Circuit breakers protect services from cascading failures")
	fmt.Println("  • CLOSED = Normal operation, watching for failures")
	fmt.Println("  • OPEN = Blocking traffic, letting service recover")
	fmt.Println("  • HALF-OPEN = Testing if service is healthy again")
	fmt.Println()
}

func renderHealthBar(health int) string {
	barLength := 20
	filled := health * barLength / 100
	
	bar := "["
	for i := 0; i < barLength; i++ {
		if i < filled {
			if health > 70 {
				bar += "\033[32m█\033[0m" // Green
			} else if health > 30 {
				bar += "\033[33m█\033[0m" // Yellow
			} else {
				bar += "\033[31m█\033[0m" // Red
			}
		} else {
			bar += "░"
		}
	}
	bar += "]"
	return bar
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func main() {
	rand.Seed(time.Now().UnixNano())
	
	game := NewGame()
	
	fmt.Println("\033[1;36m╔════════════════════════════════════════════════════════════════╗")
	fmt.Println("║           🛡️  SYSTEM DEFENDER - Circuit Breaker Game  🛡️        ║")
	fmt.Println("╚════════════════════════════════════════════════════════════════╝\033[0m")
	fmt.Println("\n🎮 Welcome to System Defender!")
	fmt.Println("\nYou're managing a Black Friday e-commerce platform.")
	fmt.Println("Protect your microservices from traffic surges and failures!")
	fmt.Println("\n📋 Before each wave, deploy circuit breakers to your services.")
	fmt.Println("\nPress Enter to start...")
	fmt.Scanln()
	
	for wave := 1; wave <= 5; wave++ {
		game.wave = wave
		failureRate := 0.1 + float64(wave-1)*0.15 // Increases each wave
		
		// Configuration phase
		game.Render()
		fmt.Println("\n⚙️  CONFIGURATION PHASE")
		fmt.Printf("Wave %d incoming! Failure rate: %.0f%%\n", wave, failureRate*100)
		fmt.Println("\nDeploy circuit breakers? (y/n for each service)")
		
		for i, svc := range game.services {
			fmt.Printf("\n[%d] %s (Health: %d%%) - Deploy circuit breaker? (y/n): ", i+1, svc.name, svc.health)
			var response string
			fmt.Scanln(&response)
			
			if strings.ToLower(response) == "y" {
				fmt.Print("  Max failures before opening (1-10): ")
				var maxFail int
				fmt.Scanln(&maxFail)
				if maxFail < 1 || maxFail > 10 {
					maxFail = 3
				}
				
				fmt.Print("  Timeout in seconds (1-10): ")
				var timeout int
				fmt.Scanln(&timeout)
				if timeout < 1 || timeout > 10 {
					timeout = 3
				}
				
				svc.circuitBreaker = NewCircuitBreaker(maxFail, time.Duration(timeout)*time.Second, 2)
				fmt.Printf("  ✅ Circuit breaker deployed! (Max fails: %d, Timeout: %ds)\n", maxFail, timeout)
			} else {
				svc.circuitBreaker = nil
				fmt.Println("  ⚠️  No protection!")
			}
		}
		
		fmt.Println("\nPress Enter to start wave...")
		fmt.Scanln()
		
		// Wave processing
		fmt.Printf("\n🌊 Wave %d starting...\n", wave)
		
		// Simulate wave in chunks so we can update display
		chunks := 5
		requestsPerChunk := game.waveRequests / chunks
		
		for chunk := 0; chunk < chunks; chunk++ {
			game.waveRequests = requestsPerChunk
			game.ProcessWave(failureRate)
			game.Render()
			fmt.Printf("⚡ Processing... %d%%\n", (chunk+1)*100/chunks)
			time.Sleep(time.Millisecond * 500)
		}
		
		// Check for game over
		allDead := true
		for _, svc := range game.services {
			if svc.health > 0 {
				allDead = false
				break
			}
		}
		
		if allDead {
			game.gameOver = true
			break
		}
		
		game.Render()
		fmt.Printf("\n✅ Wave %d complete!\n", wave)
		fmt.Println("Press Enter to continue...")
		fmt.Scanln()
		
		// Increase difficulty
		game.waveRequests += 20
	}
	
	// Game over
	clearScreen()
	fmt.Println("\033[1;36m╔════════════════════════════════════════════════════════════════╗")
	fmt.Println("║                        GAME OVER                                ║")
	fmt.Println("╚════════════════════════════════════════════════════════════════╝\033[0m")
	
	if game.gameOver {
		fmt.Println("\n💥 System failure! All services crashed!")
	} else {
		fmt.Println("\n🎉 Congratulations! You survived Black Friday!")
	}
	
	fmt.Printf("\n🏆 Final Score: %d\n", game.score)
	fmt.Println("\n📚 What you learned:")
	fmt.Println("  • Circuit breakers prevent cascading failures")
	fmt.Println("  • Configuration matters: too sensitive or too lenient both hurt")
	fmt.Println("  • Monitoring service health is critical")
	fmt.Println("  • Temporary blocking can help services recover")
	fmt.Println("\nThanks for playing! 🎮")
}