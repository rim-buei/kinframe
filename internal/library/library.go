// Package library coordinates membership checks and operations spanning stores.
package library

import (
	"context"
	"time"

	"github.com/rim-buei/kinframe/internal/auth"
	"github.com/rim-buei/kinframe/internal/media"
	"github.com/rim-buei/kinframe/internal/space"
)

type Service struct {
	Spaces *space.Store
	Media  *media.Store
}

type SpaceAccess struct {
	Space   space.Space
	Member  space.Membership
	Account auth.Account
}

type AlbumAccess struct {
	SpaceAccess
	Album media.Album
}

func (s Service) Space(ctx context.Context, id string, a auth.Account, min space.Role) (SpaceAccess, error) {
	sp, m, err := s.Spaces.RequireMembership(ctx, id, a.ID, min)
	if err != nil {
		return SpaceAccess{}, err
	}
	return SpaceAccess{Space: sp, Member: m, Account: a}, nil
}

func (s Service) Album(ctx context.Context, id string, a auth.Account, min space.Role) (AlbumAccess, error) {
	al, err := s.Media.GetAlbum(ctx, id)
	if err != nil {
		return AlbumAccess{}, err
	}
	access, err := s.Space(ctx, al.SpaceID, a, min)
	if err != nil {
		return AlbumAccess{}, err
	}
	return AlbumAccess{Album: al, SpaceAccess: access}, nil
}

type Overview struct {
	Albums  []media.AlbumCard
	Members []space.MemberView
	Invites []space.InviteLink
}

func (s Service) Overview(ctx context.Context, access SpaceAccess) (Overview, error) {
	var view Overview
	var err error
	id := access.Space.ID
	if view.Members, err = s.Spaces.ListMembers(ctx, id); err != nil {
		return Overview{}, err
	}
	if view.Albums, err = s.Media.ListAlbumCards(ctx, id); err != nil {
		return Overview{}, err
	}
	if access.Member.Role.CanCreateInvite() {
		if view.Invites, err = s.Spaces.ListInvites(ctx, id); err != nil {
			return Overview{}, err
		}
	}
	return view, nil
}

func (s Service) CreateInvite(ctx context.Context, access SpaceAccess, role space.Role, hours, maxUses *int) (space.CreatedInvite, error) {
	if !access.Member.Role.CanCreateInvite() {
		return space.CreatedInvite{}, space.ErrForbidden
	}
	if role == "" {
		role = space.RoleViewer
	}
	var expires *time.Time
	if hours != nil && *hours > 0 {
		t := time.Now().UTC().Add(time.Duration(*hours) * time.Hour)
		expires = &t
	}
	return s.Spaces.CreateInvite(ctx, access.Space.ID, access.Account.ID, role, expires, maxUses)
}

func (s Service) MediaItem(ctx context.Context, id string, accountID string, min space.Role) (media.MediaItem, error) {
	item, err := s.Media.GetMedia(ctx, id)
	if err != nil {
		return media.MediaItem{}, err
	}
	if _, _, err = s.Spaces.RequireMembership(ctx, item.SpaceID, accountID, min); err != nil {
		return media.MediaItem{}, err
	}
	return item, nil
}
