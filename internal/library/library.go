// Package library coordinates membership checks and operations spanning stores.
package library

import (
	"context"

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
