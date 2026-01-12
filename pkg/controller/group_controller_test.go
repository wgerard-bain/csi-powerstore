/*
 *
 * Copyright (c) 2024 Dell Inc. or its subsidiaries. All Rights Reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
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
	"testing"
	"time"

	csi "github.com/container-storage-interface/spec/lib/go/csi"
	"github.com/dell/csi-powerstore/v2/pkg/array"
	"github.com/dell/csi-powerstore/v2/pkg/identifiers"
	"github.com/dell/gopowerstore"
	gopowerstoremock "github.com/dell/gopowerstore/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	testArrayID           = "PS000001"
	testVolID1            = "vol-1"
	testVolID2            = "vol-2"
	testSnapGroupID       = "snap-group-1"
	testVGSName           = "test-vgs"
	testCreationTimestamp = "2024-01-15T10:30:00Z"
)

var (
	testVolumeID1       = testVolID1 + "/" + testArrayID + "/scsi"
	testVolumeID2       = testVolID2 + "/" + testArrayID + "/scsi"
	testSnapGroupFullID = testSnapGroupID + "/" + testArrayID + "/scsi"
)

// setupGroupControllerTest creates a test Service with mocked client
func setupGroupControllerTest() (*Service, *gopowerstoremock.Client) {
	mockClient := new(gopowerstoremock.Client)

	arrays := make(map[string]*array.PowerStoreArray)
	testArray := &array.PowerStoreArray{
		Endpoint:           "https://192.168.0.1/api/rest",
		Username:           "admin",
		GlobalID:           testArrayID,
		Password:           "pass",
		BlockProtocol:      identifiers.ISCSITransport,
		Insecure:           true,
		IsDefault:          true,
		Client:             mockClient,
		IP:                 "192.168.0.1",
		NASCooldownTracker: array.NewNASCooldown(time.Minute, 5),
	}
	arrays[testArrayID] = testArray

	svc := &Service{}
	svc.SetArrays(arrays)
	svc.SetDefaultArray(testArray)
	svc.Init()

	return svc, mockClient
}

// TestGroupControllerGetCapabilities tests the GroupControllerGetCapabilities method
func TestGroupControllerGetCapabilities(t *testing.T) {
	tests := []struct {
		name    string
		req     *csi.GroupControllerGetCapabilitiesRequest
		wantErr bool
	}{
		{
			name:    "should return CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT capability",
			req:     &csi.GroupControllerGetCapabilitiesRequest{},
			wantErr: false,
		},
		{
			name:    "should work with nil request",
			req:     nil,
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, _ := setupGroupControllerTest()

			resp, err := svc.GroupControllerGetCapabilities(context.Background(), tt.req)

			if tt.wantErr {
				assert.Error(t, err)
				return
			}

			assert.NoError(t, err)
			assert.NotNil(t, resp)
			assert.NotNil(t, resp.Capabilities)

			// Verify that CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT capability is present
			found := false
			for _, cap := range resp.Capabilities {
				if cap.GetRpc() != nil {
					if cap.GetRpc().GetType() == csi.GroupControllerServiceCapability_RPC_CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT {
						found = true
						break
					}
				}
			}
			assert.True(t, found, "CREATE_DELETE_GET_VOLUME_GROUP_SNAPSHOT capability should be present")
		})
	}
}

// TestCreateVolumeGroupSnapshot_CSI tests the CreateVolumeGroupSnapshot method for CSI standard
func TestCreateVolumeGroupSnapshot_CSI(t *testing.T) {
	tests := []struct {
		name      string
		req       *csi.CreateVolumeGroupSnapshotRequest
		setup     func(*gopowerstoremock.Client)
		wantErr   bool
		errCode   codes.Code
		checkResp func(*testing.T, *csi.CreateVolumeGroupSnapshotResponse)
	}{
		{
			name: "successful creation with valid source volume IDs",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{testVolumeID1, testVolumeID2},
			},
			setup: func(m *gopowerstoremock.Client) {
				// GetVolumeGroupByName returns empty (no existing group)
				m.On("GetVolumeGroupByName", mock.Anything, testVGSName).
					Return(gopowerstore.VolumeGroup{}, nil)
				// GetVolumeGroupsByVolumeID returns empty (volume not in any group)
				m.On("GetVolumeGroupsByVolumeID", mock.Anything, testVolID1).
					Return(gopowerstore.VolumeGroups{}, nil)
				// CreateVolumeGroup succeeds
				m.On("CreateVolumeGroup", mock.Anything, mock.AnythingOfType("*gopowerstore.VolumeGroupCreate")).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				// CreateVolumeGroupSnapshot succeeds
				m.On("CreateVolumeGroupSnapshot", mock.Anything, testSnapGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				// GetVolumeGroup returns the created snapshot group
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                testSnapGroupID,
						CreationTimeStamp: testCreationTimestamp,
						Volumes: []gopowerstore.Volume{
							{
								ID:    "snap-vol-1",
								Name:  "snap-1",
								State: StateReady,
								Size:  1073741824,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: testVolID1,
								},
							},
							{
								ID:    "snap-vol-2",
								Name:  "snap-2",
								State: StateReady,
								Size:  1073741824,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: testVolID2,
								},
							},
						},
					}, nil)
			},
			wantErr: false,
			checkResp: func(t *testing.T, resp *csi.CreateVolumeGroupSnapshotResponse) {
				assert.NotNil(t, resp)
				assert.NotNil(t, resp.GroupSnapshot)
				assert.Equal(t, testSnapGroupID, resp.GroupSnapshot.GroupSnapshotId)
				assert.Len(t, resp.GroupSnapshot.Snapshots, 2)
				for _, snap := range resp.GroupSnapshot.Snapshots {
					assert.True(t, snap.ReadyToUse)
				}
			},
		},
		{
			name: "empty name returns InvalidArgument",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            "",
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "name longer than 27 chars returns InvalidArgument",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            "this-name-is-way-too-long-for-vgs",
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "empty source volume IDs returns InvalidArgument",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{},
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "nil source volume IDs returns InvalidArgument",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: nil,
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "idempotent - creating same snapshot twice succeeds",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup: func(m *gopowerstoremock.Client) {
				// GetVolumeGroupByName returns existing group
				m.On("GetVolumeGroupByName", mock.Anything, testVGSName).
					Return(gopowerstore.VolumeGroup{ID: testSnapGroupID}, nil)
				// AddMembersToVolumeGroup succeeds (idempotent)
				m.On("AddMembersToVolumeGroup", mock.Anything, mock.AnythingOfType("*gopowerstore.VolumeGroupMembers"), testSnapGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)
				// CreateVolumeGroupSnapshot succeeds
				m.On("CreateVolumeGroupSnapshot", mock.Anything, testSnapGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				// GetVolumeGroup returns the snapshot group
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                testSnapGroupID,
						CreationTimeStamp: testCreationTimestamp,
						Volumes: []gopowerstore.Volume{
							{
								ID:    "snap-vol-1",
								Name:  "snap-1",
								State: StateReady,
								Size:  1073741824,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: testVolID1,
								},
							},
						},
					}, nil)
			},
			wantErr: false,
			checkResp: func(t *testing.T, resp *csi.CreateVolumeGroupSnapshotResponse) {
				assert.NotNil(t, resp)
				assert.NotNil(t, resp.GroupSnapshot)
				assert.Equal(t, testSnapGroupID, resp.GroupSnapshot.GroupSnapshotId)
			},
		},
		{
			name: "API error when getting volume group returns Internal",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroupByName", mock.Anything, testVGSName).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewAPIError())
			},
			wantErr: true,
			errCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, mockClient := setupGroupControllerTest()
			tt.setup(mockClient)

			resp, err := svc.CSICreateVolumeGroupSnapshot(context.Background(), tt.req)

			if tt.wantErr {
				assert.Error(t, err)
				st, ok := status.FromError(err)
				assert.True(t, ok)
				assert.Equal(t, tt.errCode, st.Code())
				return
			}

			assert.NoError(t, err)
			if tt.checkResp != nil {
				tt.checkResp(t, resp)
			}
		})
	}
}

// TestDeleteVolumeGroupSnapshot tests the DeleteVolumeGroupSnapshot method
func TestDeleteVolumeGroupSnapshot(t *testing.T) {
	tests := []struct {
		name    string
		req     *csi.DeleteVolumeGroupSnapshotRequest
		setup   func(*gopowerstoremock.Client)
		wantErr bool
		errCode codes.Code
	}{
		{
			name: "successful deletion",
			req: &csi.DeleteVolumeGroupSnapshotRequest{
				GroupSnapshotId: testSnapGroupFullID,
			},
			setup: func(m *gopowerstoremock.Client) {
				// GetVolumeGroup returns the snapshot group
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{
						ID: testSnapGroupID,
						Volumes: []gopowerstore.Volume{
							{ID: "snap-vol-1"},
							{ID: "snap-vol-2"},
						},
					}, nil)
				// DeleteVolumeGroup succeeds
				m.On("DeleteVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.EmptyResponse(""), nil)
			},
			wantErr: false,
		},
		{
			name: "empty group_snapshot_id returns InvalidArgument",
			req: &csi.DeleteVolumeGroupSnapshotRequest{
				GroupSnapshotId: "",
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "deletion of non-existent snapshot succeeds - idempotent",
			req: &csi.DeleteVolumeGroupSnapshotRequest{
				GroupSnapshotId: testSnapGroupFullID,
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewNotFoundError())
			},
			wantErr: false,
		},
		{
			name: "invalid group_snapshot_id format returns InvalidArgument",
			req: &csi.DeleteVolumeGroupSnapshotRequest{
				GroupSnapshotId: "invalid-format",
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "API error during deletion returns Internal",
			req: &csi.DeleteVolumeGroupSnapshotRequest{
				GroupSnapshotId: testSnapGroupFullID,
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{ID: testSnapGroupID}, nil)
				m.On("DeleteVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.EmptyResponse(""), gopowerstore.NewAPIError())
			},
			wantErr: true,
			errCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, mockClient := setupGroupControllerTest()
			tt.setup(mockClient)

			resp, err := svc.DeleteVolumeGroupSnapshot(context.Background(), tt.req)

			if tt.wantErr {
				assert.Error(t, err)
				st, ok := status.FromError(err)
				assert.True(t, ok)
				assert.Equal(t, tt.errCode, st.Code())
				return
			}

			assert.NoError(t, err)
			assert.NotNil(t, resp)
		})
	}
}

// TestGetVolumeGroupSnapshot tests the GetVolumeGroupSnapshot method
func TestGetVolumeGroupSnapshot(t *testing.T) {
	tests := []struct {
		name      string
		req       *csi.GetVolumeGroupSnapshotRequest
		setup     func(*gopowerstoremock.Client)
		wantErr   bool
		errCode   codes.Code
		checkResp func(*testing.T, *csi.GetVolumeGroupSnapshotResponse)
	}{
		{
			name: "successful retrieval",
			req: &csi.GetVolumeGroupSnapshotRequest{
				GroupSnapshotId: testSnapGroupFullID,
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                testSnapGroupID,
						CreationTimeStamp: testCreationTimestamp,
						Volumes: []gopowerstore.Volume{
							{
								ID:    "snap-vol-1",
								Name:  "snap-1",
								State: StateReady,
								Size:  1073741824,
								ProtectionData: gopowerstore.ProtectionData{
									SourceID: testVolID1,
								},
							},
						},
					}, nil)
			},
			wantErr: false,
			checkResp: func(t *testing.T, resp *csi.GetVolumeGroupSnapshotResponse) {
				assert.NotNil(t, resp)
				assert.NotNil(t, resp.GroupSnapshot)
				assert.Equal(t, testSnapGroupID, resp.GroupSnapshot.GroupSnapshotId)
				assert.Len(t, resp.GroupSnapshot.Snapshots, 1)
			},
		},
		{
			name: "empty group_snapshot_id returns InvalidArgument",
			req: &csi.GetVolumeGroupSnapshotRequest{
				GroupSnapshotId: "",
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "retrieval of non-existent snapshot returns NotFound",
			req: &csi.GetVolumeGroupSnapshotRequest{
				GroupSnapshotId: testSnapGroupFullID,
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewNotFoundError())
			},
			wantErr: true,
			errCode: codes.NotFound,
		},
		{
			name: "invalid group_snapshot_id format returns InvalidArgument",
			req: &csi.GetVolumeGroupSnapshotRequest{
				GroupSnapshotId: "invalid-format-without-slashes",
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "API error during retrieval returns Internal",
			req: &csi.GetVolumeGroupSnapshotRequest{
				GroupSnapshotId: testSnapGroupFullID,
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewAPIError())
			},
			wantErr: true,
			errCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, mockClient := setupGroupControllerTest()
			tt.setup(mockClient)

			resp, err := svc.GetVolumeGroupSnapshot(context.Background(), tt.req)

			if tt.wantErr {
				assert.Error(t, err)
				st, ok := status.FromError(err)
				assert.True(t, ok)
				assert.Equal(t, tt.errCode, st.Code())
				return
			}

			assert.NoError(t, err)
			if tt.checkResp != nil {
				tt.checkResp(t, resp)
			}
		})
	}
}

// TestCreateVolumeGroupSnapshot_CSI_EdgeCases tests edge cases for CreateVolumeGroupSnapshot
func TestCreateVolumeGroupSnapshot_CSI_EdgeCases(t *testing.T) {
	tests := []struct {
		name    string
		req     *csi.CreateVolumeGroupSnapshotRequest
		setup   func(*gopowerstoremock.Client)
		wantErr bool
		errCode codes.Code
	}{
		{
			name: "name with exactly 27 chars should succeed",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            "123456789012345678901234567", // exactly 27 chars
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroupByName", mock.Anything, "123456789012345678901234567").
					Return(gopowerstore.VolumeGroup{}, nil)
				m.On("GetVolumeGroupsByVolumeID", mock.Anything, testVolID1).
					Return(gopowerstore.VolumeGroups{}, nil)
				m.On("CreateVolumeGroup", mock.Anything, mock.AnythingOfType("*gopowerstore.VolumeGroupCreate")).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				m.On("CreateVolumeGroupSnapshot", mock.Anything, testSnapGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                testSnapGroupID,
						CreationTimeStamp: testCreationTimestamp,
						Volumes:           []gopowerstore.Volume{},
					}, nil)
			},
			wantErr: false,
		},
		{
			name: "name with 28 chars should fail",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            "1234567890123456789012345678", // 28 chars
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup:   func(m *gopowerstoremock.Client) {},
			wantErr: true,
			errCode: codes.InvalidArgument,
		},
		{
			name: "volume already in a volume group - uses existing group",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup: func(m *gopowerstoremock.Client) {
				// No group found by name
				m.On("GetVolumeGroupByName", mock.Anything, testVGSName).
					Return(gopowerstore.VolumeGroup{}, nil)
				// But volume is already in a group
				m.On("GetVolumeGroupsByVolumeID", mock.Anything, testVolID1).
					Return(gopowerstore.VolumeGroups{
						VolumeGroup: []gopowerstore.VolumeGroup{
							{ID: "existing-group-id"},
						},
					}, nil)
				// Add members to existing group
				m.On("AddMembersToVolumeGroup", mock.Anything, mock.AnythingOfType("*gopowerstore.VolumeGroupMembers"), "existing-group-id").
					Return(gopowerstore.EmptyResponse(""), nil)
				// Create snapshot on existing group
				m.On("CreateVolumeGroupSnapshot", mock.Anything, "existing-group-id", mock.Anything).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{
						ID:                testSnapGroupID,
						CreationTimeStamp: testCreationTimestamp,
						Volumes:           []gopowerstore.Volume{},
					}, nil)
			},
			wantErr: false,
		},
		{
			name: "error creating volume group returns Internal",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroupByName", mock.Anything, testVGSName).
					Return(gopowerstore.VolumeGroup{}, nil)
				m.On("GetVolumeGroupsByVolumeID", mock.Anything, testVolID1).
					Return(gopowerstore.VolumeGroups{}, nil)
				m.On("CreateVolumeGroup", mock.Anything, mock.AnythingOfType("*gopowerstore.VolumeGroupCreate")).
					Return(gopowerstore.CreateResponse{}, gopowerstore.NewAPIError())
			},
			wantErr: true,
			errCode: codes.Internal,
		},
		{
			name: "error creating volume group snapshot returns Internal",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroupByName", mock.Anything, testVGSName).
					Return(gopowerstore.VolumeGroup{}, nil)
				m.On("GetVolumeGroupsByVolumeID", mock.Anything, testVolID1).
					Return(gopowerstore.VolumeGroups{}, nil)
				m.On("CreateVolumeGroup", mock.Anything, mock.AnythingOfType("*gopowerstore.VolumeGroupCreate")).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				m.On("CreateVolumeGroupSnapshot", mock.Anything, testSnapGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{}, gopowerstore.NewAPIError())
			},
			wantErr: true,
			errCode: codes.Internal,
		},
		{
			name: "error getting volume group snapshot details returns Internal",
			req: &csi.CreateVolumeGroupSnapshotRequest{
				Name:            testVGSName,
				SourceVolumeIds: []string{testVolumeID1},
			},
			setup: func(m *gopowerstoremock.Client) {
				m.On("GetVolumeGroupByName", mock.Anything, testVGSName).
					Return(gopowerstore.VolumeGroup{}, nil)
				m.On("GetVolumeGroupsByVolumeID", mock.Anything, testVolID1).
					Return(gopowerstore.VolumeGroups{}, nil)
				m.On("CreateVolumeGroup", mock.Anything, mock.AnythingOfType("*gopowerstore.VolumeGroupCreate")).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				m.On("CreateVolumeGroupSnapshot", mock.Anything, testSnapGroupID, mock.Anything).
					Return(gopowerstore.CreateResponse{ID: testSnapGroupID}, nil)
				m.On("GetVolumeGroup", mock.Anything, testSnapGroupID).
					Return(gopowerstore.VolumeGroup{}, gopowerstore.NewAPIError())
			},
			wantErr: true,
			errCode: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, mockClient := setupGroupControllerTest()
			tt.setup(mockClient)

			resp, err := svc.CSICreateVolumeGroupSnapshot(context.Background(), tt.req)

			if tt.wantErr {
				assert.Error(t, err)
				st, ok := status.FromError(err)
				assert.True(t, ok)
				assert.Equal(t, tt.errCode, st.Code())
				return
			}

			assert.NoError(t, err)
			assert.NotNil(t, resp)
		})
	}
}
