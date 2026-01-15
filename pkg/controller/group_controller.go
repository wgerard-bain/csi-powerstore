/*
 *
 * Copyright © 2024 Dell Inc. or its subsidiaries. All Rights Reserved.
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

	"github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/dell/csi-powerstore/v2/pkg/array"
	"github.com/dell/gopowerstore"
	log "github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// GroupControllerService is a wrapper that implements the CSI standard GroupControllerServer interface.
// This is needed because the Dell extension and CSI standard both define CreateVolumeGroupSnapshot
// with different signatures, and Go doesn't allow methods with the same name but different signatures.
type GroupControllerService struct {
	svc *Service
}

// NewGroupControllerService creates a new GroupControllerService wrapper
func NewGroupControllerService(svc *Service) *GroupControllerService {
	return &GroupControllerService{svc: svc}
}

// GroupControllerGetCapabilities returns the capabilities of the group controller service
func (g *GroupControllerService) GroupControllerGetCapabilities(_ context.Context, _ *csi.GroupControllerGetCapabilitiesRequest) (*csi.GroupControllerGetCapabilitiesResponse, error) {
	log.Info("GroupControllerGetCapabilities called")
	defer log.Info("GroupControllerGetCapabilities completed")

	return &csi.GroupControllerGetCapabilitiesResponse{
		Capabilities: []*csi.GroupControllerServiceCapability{
			{
				Type: &csi.GroupControllerServiceCapability_Rpc{
					Rpc: &csi.GroupControllerServiceCapability_RPC{
						Type: csi.GroupControllerServiceCapability_RPC_CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT,
					},
				},
			},
		},
	}, nil
}

// CreateVolumeGroupSnapshot creates a volume group snapshot (CSI standard implementation)
func (g *GroupControllerService) CreateVolumeGroupSnapshot(ctx context.Context, req *csi.CreateVolumeGroupSnapshotRequest) (*csi.CreateVolumeGroupSnapshotResponse, error) {
	log.Infof("CreateVolumeGroupSnapshot (CSI) called with name: %s, source_volume_ids: %v", req.Name, req.SourceVolumeIds)
	defer log.Info("CreateVolumeGroupSnapshot (CSI) completed")

	// Validate request
	if err := validateCreateVolumeGroupSnapshotRequest(req); err != nil {
		log.Errorf("Error validating CreateVolumeGroupSnapshot request: %v", err)
		return nil, err
	}

	// Parse the first volume ID to get the array information
	parsedVolHandle := strings.Split(req.SourceVolumeIds[0], "/")
	var arrayID string
	if len(parsedVolHandle) >= 2 {
		arrayID = parsedVolHandle[1]
	}

	arr, ok := g.svc.Arrays()[arrayID]
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "failed to find array with ID %s", arrayID)
	}

	// Extract source volume UUIDs (strip array and protocol info)
	var sourceVols []string
	for _, v := range req.SourceVolumeIds {
		sourceVols = append(sourceVols, strings.Split(v, "/")[0])
	}

	// Create or get existing volume group
	existingVgID, err := g.getOrCreateVolumeGroup(ctx, arr, req.Name, sourceVols)
	if err != nil {
		return nil, err
	}

	// Create volume group snapshot
	reqParams := gopowerstore.VolumeGroupSnapshotCreate{
		Name: req.Name,
	}

	resp, err := arr.GetClient().CreateVolumeGroupSnapshot(ctx, existingVgID, &reqParams)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
			return nil, status.Errorf(codes.Internal, "error creating volume group snapshot: %s", err.Error())
		}
	}

	// Get the created volume group snapshot details
	volGroup, err := arr.GetClient().GetVolumeGroup(ctx, resp.ID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "error getting volume group snapshot details: %s", err.Error())
	}

	// Convert to CSI response format
	groupSnapshot := g.convertToCSIGroupSnapshot(volGroup, req.SourceVolumeIds, arrayID)

	return &csi.CreateVolumeGroupSnapshotResponse{
		GroupSnapshot: groupSnapshot,
	}, nil
}

// DeleteVolumeGroupSnapshot deletes a volume group snapshot
func (g *GroupControllerService) DeleteVolumeGroupSnapshot(ctx context.Context, req *csi.DeleteVolumeGroupSnapshotRequest) (*csi.DeleteVolumeGroupSnapshotResponse, error) {
	log.Infof("DeleteVolumeGroupSnapshot called with group_snapshot_id: %s", req.GroupSnapshotId)
	defer log.Info("DeleteVolumeGroupSnapshot completed")

	// Validate request
	if req.GroupSnapshotId == "" {
		return nil, status.Error(codes.InvalidArgument, "group_snapshot_id is required")
	}

	// Parse the group snapshot ID - format: groupID/arrayID or just groupID
	parts := strings.Split(req.GroupSnapshotId, "/")
	groupID := parts[0]

	// Try to find the array - check all arrays if not specified
	var arr *array.PowerStoreArray
	var arrayID string

	if len(parts) >= 2 {
		arrayID = parts[1]
		var ok bool
		arr, ok = g.svc.Arrays()[arrayID]
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "failed to find array with ID %s", arrayID)
		}
	} else {
		// If no array specified, try default array
		arr = g.svc.DefaultArray()
		arrayID = arr.GlobalID
	}

	// Delete the volume group snapshot
	_, err := arr.GetClient().DeleteVolumeGroup(ctx, groupID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			// Already deleted - return success (idempotency)
			log.Infof("Volume group snapshot %s not found, may have been already deleted", groupID)
			return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
		}
		return nil, status.Errorf(codes.Internal, "error deleting volume group snapshot: %s", err.Error())
	}

	log.Infof("Successfully deleted volume group snapshot %s", groupID)
	return &csi.DeleteVolumeGroupSnapshotResponse{}, nil
}

// GetVolumeGroupSnapshot retrieves information about an existing volume group snapshot
func (g *GroupControllerService) GetVolumeGroupSnapshot(ctx context.Context, req *csi.GetVolumeGroupSnapshotRequest) (*csi.GetVolumeGroupSnapshotResponse, error) {
	log.Infof("GetVolumeGroupSnapshot called with group_snapshot_id: %s", req.GroupSnapshotId)
	defer log.Info("GetVolumeGroupSnapshot completed")

	// Validate request
	if req.GroupSnapshotId == "" {
		return nil, status.Error(codes.InvalidArgument, "group_snapshot_id is required")
	}

	// Parse the group snapshot ID - format: groupID/arrayID or just groupID
	parts := strings.Split(req.GroupSnapshotId, "/")
	groupID := parts[0]

	// Try to find the array
	var arr *array.PowerStoreArray
	var arrayID string

	if len(parts) >= 2 {
		arrayID = parts[1]
		var ok bool
		arr, ok = g.svc.Arrays()[arrayID]
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "failed to find array with ID %s", arrayID)
		}
	} else {
		// If no array specified, try default array
		arr = g.svc.DefaultArray()
		arrayID = arr.GlobalID
	}

	// Get the volume group snapshot details
	volGroup, err := arr.GetClient().GetVolumeGroup(ctx, groupID)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); ok && apiError.NotFound() {
			return nil, status.Errorf(codes.NotFound, "volume group snapshot %s not found", groupID)
		}
		return nil, status.Errorf(codes.Internal, "error getting volume group snapshot: %s", err.Error())
	}

	// Build source volume IDs from the snapshots' source information
	var sourceVolumeIDs []string
	protocol := "scsi" // Default to scsi for block volumes
	for _, v := range volGroup.Volumes {
		if v.ProtectionData.SourceID != "" {
			sourceVolumeIDs = append(sourceVolumeIDs, v.ProtectionData.SourceID+"/"+arrayID+"/"+protocol)
		}
	}

	// Convert to CSI response format
	groupSnapshot := g.convertToCSIGroupSnapshot(volGroup, sourceVolumeIDs, arrayID)

	return &csi.GetVolumeGroupSnapshotResponse{
		GroupSnapshot: groupSnapshot,
	}, nil
}

// validateCreateVolumeGroupSnapshotRequest validates the CSI CreateVolumeGroupSnapshot request
func validateCreateVolumeGroupSnapshotRequest(req *csi.CreateVolumeGroupSnapshotRequest) error {
	if req.Name == "" {
		return status.Error(codes.InvalidArgument, "Name is required")
	}

	// Name must be less than 28 chars because snapshots are named with -<index>
	if len(req.Name) > 27 {
		return status.Errorf(codes.InvalidArgument, "requested name %s longer than 27 character max", req.Name)
	}

	if len(req.SourceVolumeIds) == 0 {
		return status.Error(codes.InvalidArgument, "Source volumes are not present")
	}

	return nil
}

// getOrCreateVolumeGroup gets an existing volume group or creates a new one
func (g *GroupControllerService) getOrCreateVolumeGroup(ctx context.Context, arr *array.PowerStoreArray, name string, sourceVols []string) (string, error) {
	// Check if volume group already exists
	gotVg, err := arr.GetClient().GetVolumeGroupByName(ctx, name)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.NotFound()) {
			return "", status.Errorf(codes.Internal, "Error getting volume group by name: %s", err.Error())
		}
	}

	if gotVg.ID != "" {
		// Volume group exists - add members if needed
		_, err := arr.GetClient().AddMembersToVolumeGroup(ctx, &gopowerstore.VolumeGroupMembers{VolumeIDs: sourceVols}, gotVg.ID)
		if err != nil {
			if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
				return "", status.Errorf(codes.Internal, "error adding volume group members: %s", err.Error())
			}
		}
		return gotVg.ID, nil
	}

	// Check if volumes are already part of another volume group
	r, err := arr.GetClient().GetVolumeGroupsByVolumeID(ctx, sourceVols[0])
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.NotFound()) {
			return "", status.Errorf(codes.Internal, "error getting volume group by volume ID: %s", err.Error())
		}
	}

	if len(r.VolumeGroup) > 0 {
		return r.VolumeGroup[0].ID, nil
	}

	// Create new volume group
	vgParams := gopowerstore.VolumeGroupCreate{
		Name:      name,
		VolumeIDs: sourceVols,
	}

	resp, err := arr.GetClient().CreateVolumeGroup(ctx, &vgParams)
	if err != nil {
		if apiError, ok := err.(gopowerstore.APIError); !(ok && apiError.VolumeNameIsAlreadyUse()) {
			return "", status.Errorf(codes.Internal, "error creating volume group: %s", err.Error())
		}
	}

	return resp.ID, nil
}

// convertToCSIGroupSnapshot converts PowerStore volume group to CSI VolumeGroupSnapshot
func (g *GroupControllerService) convertToCSIGroupSnapshot(volGroup gopowerstore.VolumeGroup, sourceVolumeIDs []string, arrayID string) *csi.VolumeGroupSnapshot {
	// Parse creation time
	creationTime, _ := time.Parse(time.RFC3339, volGroup.CreationTimeStamp)

	// Build snapshots list
	var snapshots []*csi.Snapshot
	protocol := "scsi" // Default to scsi for block volumes

	for _, v := range volGroup.Volumes {
		readyToUse := v.State == StateReady

		// Find matching source volume ID
		var sourceVolumeID string
		for _, srcID := range sourceVolumeIDs {
			srcUUID := strings.Split(srcID, "/")[0]
			if v.ProtectionData.SourceID == srcUUID {
				sourceVolumeID = srcID
				break
			}
		}
		if sourceVolumeID == "" && v.ProtectionData.SourceID != "" {
			sourceVolumeID = v.ProtectionData.SourceID + "/" + arrayID + "/" + protocol
		}

		snapshots = append(snapshots, &csi.Snapshot{
			SnapshotId:     v.ID + "/" + arrayID + "/" + protocol,
			SourceVolumeId: sourceVolumeID,
			CreationTime:   timestamppb.New(creationTime),
			ReadyToUse:     readyToUse,
			SizeBytes:      v.Size,
		})
	}

	// Determine overall ready state
	readyToUse := true
	for _, snap := range snapshots {
		if !snap.ReadyToUse {
			readyToUse = false
			break
		}
	}

	return &csi.VolumeGroupSnapshot{
		GroupSnapshotId: volGroup.ID,
		Snapshots:       snapshots,
		CreationTime:    timestamppb.New(creationTime),
		ReadyToUse:      readyToUse,
	}
}
