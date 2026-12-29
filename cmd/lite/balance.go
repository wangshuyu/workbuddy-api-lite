package main

import (
	"context"
	"sync"
	"time"

	"github.com/wangshuyu/workbuddy2api-test/internal/auth"
)

type creditBalance struct {
	Balance  int64  `json:"balance"`
	Total    int64  `json:"total"`
	Unit     string `json:"unit"`
	Active   bool   `json:"is_active"`
	Accounts int    `json:"accounts"`
	Failed   int    `json:"failed_accounts"`
}

// Read a snapshot without advancing chat rotation or exposing account identities.
func queryBalance(ctx context.Context, accounts []*auth.Auth) creditBalance {
	result := creditBalance{Unit: "积分", Failed: len(accounts)}
	var wg sync.WaitGroup
	var lock sync.Mutex
	workers := min(4, len(accounts))
	for i := range workers {
		wg.Go(func() {
			for j := i; j < len(accounts); j += workers {
				if ctx.Err() != nil {
					return
				}
				a := accounts[j]
				if up.RefreshTokenIfNeeded(a, 10*time.Minute) != nil {
					continue
				}
				remain, total, err := up.UserResource(a)
				if err != nil {
					continue
				}
				lock.Lock()
				result.Accounts++
				result.Failed--
				result.Balance += remain
				result.Total += total
				lock.Unlock()
			}
		})
	}
	wg.Wait()
	result.Active = result.Accounts > 0
	return result
}
