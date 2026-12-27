// replyData.go
package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

const userReplyCacheTTL = 7 * time.Minute

type cachedUserReply struct {
	reply     UserReply
	expiresAt time.Time
}

type userReplyCall struct {
	done  chan struct{}
	reply UserReply
	err   error
}

type userReplyCache struct {
	mu       sync.Mutex
	entries  map[string]cachedUserReply
	inFlight map[string]*userReplyCall
}

func (c *userReplyCache) getOrStart(discordID string) (cached UserReply, call *userReplyCall, cacheHit, leader bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if cached, ok := c.entries[discordID]; ok {
		if now.Before(cached.expiresAt) {
			return cloneUserReply(cached.reply), nil, true, false
		}
		delete(c.entries, discordID)
	}
	if call, ok := c.inFlight[discordID]; ok {
		return UserReply{}, call, false, false
	}
	if c.inFlight == nil {
		c.inFlight = make(map[string]*userReplyCall)
	}
	call = &userReplyCall{done: make(chan struct{})}
	c.inFlight[discordID] = call
	return UserReply{}, call, false, true
}

func (c *userReplyCache) finish(discordID string, call *userReplyCall, reply UserReply, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err == nil {
		now := time.Now()
		if c.entries == nil {
			c.entries = make(map[string]cachedUserReply)
		}
		for id, cached := range c.entries {
			if !now.Before(cached.expiresAt) {
				delete(c.entries, id)
			}
		}
		c.entries[discordID] = cachedUserReply{
			reply:     cloneUserReply(reply),
			expiresAt: now.Add(userReplyCacheTTL),
		}
	}
	call.reply = cloneUserReply(reply)
	call.err = err
	delete(c.inFlight, discordID)
	close(call.done)
}

func cloneUserReply(reply UserReply) UserReply {
	if reply.UserName != nil {
		userName := *reply.UserName
		reply.UserName = &userName
	}
	if reply.AvatarURL != nil {
		avatarURL := *reply.AvatarURL
		reply.AvatarURL = &avatarURL
	}
	if reply.Roles != nil {
		reply.Roles = slices.Clone(reply.Roles)
	}
	return reply
}

type UserReply struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"displayName"`
	UserName    *string  `json:"username"`
	AvatarURL   *string  `json:"avatarUrl"`
	Roles       []string `json:"roles"`
}

func (a *AuthStruct) generateUserReply(ctx context.Context, discordID string) (UserReply, error) {
	cached, call, cacheHit, leader := a.replyCache.getOrStart(discordID)
	if cacheHit {
		return cached, nil
	}
	if !leader {
		select {
		case <-ctx.Done():
			return UserReply{}, ctx.Err()
		case <-call.done:
			return cloneUserReply(call.reply), call.err
		}
	}
	reply, err := a.generateUserReplyFromDiscord(ctx, discordID)
	a.replyCache.finish(discordID, call, reply, err)
	return cloneUserReply(reply), err
}

func (a *AuthStruct) generateUserReplyFromDiscord(ctx context.Context, discordID string) (UserReply, error) {
	if a.loginOverrideDiscordID != "" && discordID == a.loginOverrideDiscordID {
		return UserReply{
			ID:          discordID,
			DisplayName: a.loginOverrideDisplayName,
			Roles:       []string{},
		}, nil
	}

	guildMember, err := a.discordClient.GetGuildMember(ctx, testServerID, discordID)
	if err != nil {
		return UserReply{}, err
	}
	if guildMember == nil {
		return UserReply{}, errors.New("user not found")
	}
	memberAvailable := guildMember.User != nil
	var userName string

	if memberAvailable {
		userName = guildMember.User.Username
	} else {
		userName = "Discord did a fucky-wucky"
	}

	var displayName string
	if guildMember.Nick != nil && *guildMember.Nick != "" {
		displayName = *guildMember.Nick
	} else {
		displayName = userName
	}

	var avatar *string
	if guildMember.Avatar != nil {
		avatar = guildMember.Avatar
	} else {
		if !memberAvailable {
			avatar = nil
		} else {
			avatar = guildMember.User.Avatar
		}
	}
	var roles []string
	if guildMember.Roles != nil {
		roles = []string{}
		if slices.Contains(guildMember.Roles, rdmParticipationRoleID) {
			roles = append(roles, "voter")
		}

		if slices.Contains(guildMember.Roles, rdmViceAdminRoleID) {
			roles = append(roles, "admin")
		}

		if slices.Contains(guildMember.Roles, rdmAdminRoleID) {
			roles = append(roles, "admin")
		}
	} else {
		roles = nil
	}
	return UserReply{
		ID:          discordID,
		DisplayName: displayName,
		UserName:    &userName,
		AvatarURL:   generateDiscordAvatarURL(discordID, avatar),
		Roles:       roles,
	}, nil
}

func generateDiscordAvatarURL(discordID string, avatarHash *string) *string {
	if avatarHash == nil {
		return nil
	}
	url := `https://cdn.discordapp.com/avatars/` + discordID + `/` + *avatarHash
	return &url
}
