/*
 *
 * Copyright © 2022-2024 Dell Inc. or its subsidiaries. All Rights Reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *      http://www.apache.org/licenses/LICENSE-2.0
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 */

package controller

import (
	"context"
	"strings"
	"time"

	csi "github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/dell/csi-powerstore/v2/pkg/array"
	"github.com/dell/gopowerstore"
	log "github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// GroupControllerGetCapabilities returns the capabilities of the group controller service
func (s *Service) GroupControllerGetCapabilities(ctx context.Context, req *csi.GroupControllerGetCapabilitiesRequest) (*csi.GroupControllerGetCapabilitiesResponse, error) {
	log.Infof("GroupControllerGetCapabilities called with req: %v", req)
	defer log.Info("GroupControllerGetCapabilities completed")

	return &csi.GroupControllerGetCapabilitiesResponse{
		Capabilities: []*csi.GroupControllerCapability{
			{
				Type: &csi.GroupControllerCapability_Rpc{
					Rpc: &csi.GroupControllerCapability_RPC{
						Type: csi.GroupControllerCapability_RPC_CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT,
					},
				},
			},
		},
	}, nil
}

// CreateVolumeGroupSnapshot creates a volume group snapshot (CSI standard implementation)
func (s *Service) CreateVolumeGroupSnapshot(ctx context.Context, req *csi.CreateVolumeGroupSnapshotRequest) (*csi.CreateVolumeGroupSnapshotResponse, error) {
	log.Infof("CreateVolumeGroupSnapshot called with req: %v", req)
	defer log.Info("CreateVolumeGroupSnapshot completed")

	// Validate request
	if req.GetName() == "" {
		return nil, status.Error(codes.InvalidArgument, "CreateVolumeGroupSnapshotRequest needs Name to be set")
	}

	// name must be less than 28 chars, because we name snapshots with -<index>, and index can at most be 3 chars
	if len(req.GetName()) > 27 {
		return nil, status.Errorf(codes.InvalidArgument, "Requested name %s longer than 27 character max", req.GetName())
	}

	if len(req.GetSourceVolumeIds()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "Source volumes are not present")
	}

	// Call the shared internal implementation
	result, err := s.createVolumeGroupSnapshotInternal(ctx, req.GetName(), "", req.GetSourceVolumeIds())
	if err != nil {
		return nil, err
	}

	// Build CSI standard response
	snapshots := make([]*csi.Snapshot, len(result.Snapshots))
	for i, snap := range result.Snapshots {
		snapshots[i] = &csi.Snapshot{
			SnapshotId:     snap.SnapID,
			SourceVolumeId: snap.SourceID,
			CreationTime:   timestamppb.New(time.Unix(0, snap.CreationTime)),
			ReadyToUse:     snap.ReadyToUse,
			SizeBytes:      snap.CapacityBytes,
		}
	}

	return &csi.CreateVolumeGroupSnapshotResponse{
		GroupSnapshot: &csi.VolumeGroupSnapshot{
			GroupSnapshotId: result.SnapshotGroupID,
			Snapshots:       snapshots,
			CreationTime:    timestamppb.New(time.Unix(0, result.CreationTime)),
			ReadyToUse:      true,
		},
	}, nil
}

// DeleteVolumeGroupSnapshot deletes a volume group snapshot (CSI standard implementation)
func (s *Service) DeleteVolumeGroupSnapshot(ctx context.Context, req *csi.DeleteVolumeGroupSnapshotRequest) (*csi.DeleteVolumeGroupSnapshotResponse, error) {
	log.Infof("DeleteVolumeGroupSnapshot called with req: %v", req)
	defer log.Info("DeleteVolumeGroupSnapshot completed")

	groupSnapshotID := req.GetGroupSnapshotId()
	if groupSnapshotID == "" {
		return nil, status.Error(codes.InvalidArgument, "group snapshot ID to be deleted is required")
	}

	// Parse the group snapshot ID to get array info
	// The snapshot IDs in the request have the format: {uuid}/{arrayGlobalID}/{protocol}
	// We can use them to determine the array
	var arrayID string
	for _, snapID := range req.GetSnapshotIds() {
		parts := strings.Split(snapID, "/")
		if len(parts) >= 2 {
			arrayID = parts[1]
			break
		}
	}

	// If no snapshot IDs provided, try to find the volume group across arrays
	if arrayID == "" {
		for arrID, arr := range s.Arrays() {
			_, err := arr.GetClient().GetVolumeGroup(ctx, groupSnapshotID)
			if err == nil {
				arrayID = arrID
				break
			}
		}
	}

	if arrayID == "" {
		// Volume group not found - return success (idempotent)
		return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
	}

	arr, ok := s.Arrays()[arrayID]
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "failed to find array with given ID")
	}

	_, err := arr.GetClient().DeleteVolumeGroup(ctx, groupSnapshotID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
		}
		return nil, status.Errorf(codes.Internal, "failed to delete volume group snapshot: %s", err.Error())
	}

	return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
}

// GetVolumeGroupSnapshot retrieves a volume group snapshot (CSI standard implementation)
func (s *Service) GetVolumeGroupSnapshot(ctx context.Context, req *csi.GetVolumeGroupSnapshotRequest) (*csi.GetVolumeGroupSnapshotResponse, error) {
	log.Infof("GetVolumeGroupSnapshot called with req: %v", req)
	defer log.Info("GetVolumeGroupSnapshot completed")

	groupSnapshotID := req.GetGroupSnapshotId()
	if groupSnapshotID == "" {
		return nil, status.Error(codes.InvalidArgument, "group snapshot ID is required")
	}

	// Parse the snapshot IDs to get the array and protocol info
	var arrayID, protocol string
	for _, snapID := range req.GetSnapshotIds() {
		parts := strings.Split(snapID, "/")
		if len(parts) >= 3 {
			arrayID = parts[1]
			protocol = parts[2]
			break
		}
	}

	// If no snapshot IDs provided, search across arrays
	var volGroup gopowerstore.VolumeGroup
	var foundArrayID string
	if arrayID == "" {
		for arrID, arr := range s.Arrays() {
			vg, err := arr.GetClient().GetVolumeGroup(ctx, groupSnapshotID)
			if err == nil {
				volGroup = vg
				foundArrayID = arrID
				break
			}
		}
		if foundArrayID == "" {
			return nil, status.Errorf(codes.NotFound, "volume group snapshot %s not found", groupSnapshotID)
		}
		arrayID = foundArrayID
		protocol = "scsi" // default protocol if not provided
	} else {
		arr, ok := s.Arrays()[arrayID]
		if !ok {
			return nil, status.Error(codes.InvalidArgument, "failed to find array with given ID")
		}

		var err error
		volGroup, err = arr.GetClient().GetVolumeGroup(ctx, groupSnapshotID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
				return nil, status.Errorf(codes.NotFound, "volume group snapshot %s not found", groupSnapshotID)
			}
			return nil, status.Errorf(codes.Internal, "failed to get volume group snapshot: %s", err.Error())
		}
	}

	// Parse creation time
	creationTime, _ := time.Parse(time.RFC3339, volGroup.CreationTimeStamp)

	// Build snapshots list
	snapshots := make([]*csi.Snapshot, 0, len(volGroup.Volumes))
	for _, v := range volGroup.Volumes {
		readyToUse := v.State == StateReady
		snapshots = append(snapshots, &csi.Snapshot{
			SnapshotId:     v.ID + "/" + arrayID + "/" + protocol,
			SourceVolumeId: v.ProtectionData.SourceID + "/" + arrayID + "/" + protocol,
			CreationTime:   timestamppb.New(creationTime),
			ReadyToUse:     readyToUse,
			SizeBytes:      v.Size,
		})
	}

	return &csi.GetVolumeGroupSnapshotResponse{
		GroupSnapshot: &csi.VolumeGroupSnapshot{
			GroupSnapshotId: volGroup.ID,
			Snapshots:       snapshots,
			CreationTime:    timestamppb.New(creationTime),
			ReadyToUse:      true,
		},
	}, nil
}

// createVGSResult holds the result of creating a volume group snapshot
type createVGSResult struct {
	SnapshotGroupID string
	Snapshots       []snapshotInfo
	CreationTime    int64
}

// snapshotInfo holds information about an individual snapshot in a volume group
type snapshotInfo struct {
	Name          string
	SnapID        string
	ReadyToUse    bool
	CapacityBytes int64
	SourceID      string
	CreationTime  int64
}

// createVolumeGroupSnapshotInternal is the shared implementation for creating volume group snapshots
// used by both the Dell extension and CSI standard CreateVolumeGroupSnapshot
func (s *Service) createVolumeGroupSnapshotInternal(ctx context.Context, name, description string, sourceVolumeIDs []string) (*createVGSResult, error) {
	var reqParams gopowerstore.VolumeGroupSnapshotCreate
	reqParams.Name = name
	reqParams.Description = description

	parsedVolHandle := strings.Split(sourceVolumeIDs[0], "/")
	var arr string
	if len(parsedVolHandle) >= 2 {
		arr = parsedVolHandle[1]
	}

	var sourceVols []string
	var volGroup gopowerstore.VolumeGroup
	var int64CreationTime int64
	var existingVgID string

	for _, v := range sourceVolumeIDs {
		sourceVols = append(sourceVols, strings.Split(v, "/")[0])
	}

	// To create volume group
	vgParams := gopowerstore.VolumeGroupCreate{
		Name:        name,
		Description: description,
		VolumeIDs:   sourceVols,
	}

	gotVg, err := s.Arrays()[arr].GetClient().GetVolumeGroupByName(ctx, name)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.NotFound()) {
			return nil, status.Errorf(codes.Internal, "Error getting volume group by name: %s", err.Error())
		}
	}

	// Check whether volume group already exists, if yes proceed to create a snapshot else create a new volume group
	if gotVg.ID != "" {
		// taking the existing volume group to re-create
		existingVgID = gotVg.ID
		// add members to existing volume group before taking snapshot
		_, err := s.Arrays()[arr].GetClient().AddMembersToVolumeGroup(ctx, &gopowerstore.VolumeGroupMembers{VolumeIDs: sourceVols}, existingVgID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "Error adding volume group members: %s", err.Error())
			}
		}
	} else {
		r, err := s.Arrays()[arr].GetClient().GetVolumeGroupsByVolumeID(ctx, vgParams.VolumeIDs[0])
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.NotFound()) {
				return nil, status.Errorf(codes.Internal, "Error getting volume group by volume ID: %s", err.Error())
			}
		}
		if len(r.VolumeGroup) == 0 {
			resp, err := s.Arrays()[arr].GetClient().CreateVolumeGroup(ctx, &vgParams)
			if err != nil {
				if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
					return nil, status.Errorf(codes.Internal, "Error creating volume group: %s", err.Error())
				}
			}
			if resp.ID != "" {
				existingVgID = resp.ID
			}
		} else {
			existingVgID = r.VolumeGroup[0].ID
		}
	}

	result := &createVGSResult{}

	if existingVgID != "" {
		resp, err := s.Arrays()[arr].GetClient().CreateVolumeGroupSnapshot(ctx, existingVgID, &reqParams)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "Error creating volume group snapshot: %s", err.Error())
			}
		}

		volGroup, err = s.Arrays()[arr].GetClient().GetVolumeGroup(ctx, resp.ID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return nil, status.Errorf(codes.Internal, "Error getting volume group snapshot: %s", err.Error())
			}
		}
		etime, _ := time.Parse(time.RFC3339, volGroup.CreationTimeStamp)
		int64CreationTime = etime.Unix() * 1000000000 // we need to convert to nano seconds

		for _, v := range volGroup.Volumes {
			var snapState bool
			if v.State == StateReady {
				snapState = true
			}
			volID := strings.Split(sourceVolumeIDs[0], "/")
			if len(volID) >= 3 {
				result.Snapshots = append(result.Snapshots, snapshotInfo{
					Name:          v.Name,
					SnapID:        v.ID + "/" + arr + "/" + volID[2],
					ReadyToUse:    snapState,
					CapacityBytes: v.Size,
					SourceID:      v.ProtectionData.SourceID + "/" + arr + "/" + volID[2],
					CreationTime:  int64CreationTime,
				})
			}
		}

		result.SnapshotGroupID = volGroup.ID
		result.CreationTime = int64CreationTime
	}

	return result, nil
}
