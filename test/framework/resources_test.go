/*
Copyright Coraza Kubernetes Operator contributors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package framework

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	gatewayfake "sigs.k8s.io/gateway-api/pkg/client/clientset/versioned/fake"
)

func TestBuildBackendNetworkPolicy(t *testing.T) {
	netpol := buildBackendNetworkPolicy("openshift-ingress", "root-gateway-abc123")

	assert.Equal(t, "openshift-ingress", netpol.Namespace)
	assert.Equal(t, "root-gateway-abc123", netpol.Name)
	assert.Equal(t, map[string]string{"app": "root-gateway-abc123"}, netpol.Spec.PodSelector.MatchLabels)
	if assert.Len(t, netpol.Spec.PolicyTypes, 1) {
		assert.Equal(t, networkingv1.PolicyTypeIngress, netpol.Spec.PolicyTypes[0])
	}
	// An empty rule allows all sources, which is required because the Gateway
	// may reach the backend from any pod IP and direct port-forwards originate
	// from the node.
	require.Len(t, netpol.Spec.Ingress, 1)
	assert.Empty(t, netpol.Spec.Ingress[0].From)
	assert.Empty(t, netpol.Spec.Ingress[0].Ports)
}

func TestOwnsNamespace(t *testing.T) {
	s := &Scenario{namespaces: []string{"owned-a", "owned-b"}}

	for _, ns := range []string{"owned-a", "owned-b"} {
		assert.True(t, s.ownsNamespace(ns), "ownsNamespace(%q)", ns)
	}
	assert.False(t, s.ownsNamespace("openshift-ingress"))
}

func TestShouldCreateBackendNetworkPolicy(t *testing.T) {
	s := &Scenario{namespaces: []string{"owned"}}

	assert.False(t, s.shouldCreateBackendNetworkPolicy("owned"))
	assert.True(t, s.shouldCreateBackendNetworkPolicy("openshift-ingress"))
}

func TestCreateGatewayServiceAccountPlacement(t *testing.T) {
	newScenario := func(t *testing.T, ownedNamespaces ...string) (*Scenario, *fake.Clientset) {
		t.Helper()
		kubeClient := fake.NewSimpleClientset()
		return &Scenario{
			T: t,
			F: &Framework{
				KubeClient:       kubeClient,
				GatewayAPIClient: gatewayfake.NewSimpleClientset(),
			},
			namespaces: ownedNamespaces,
		}, kubeClient
	}

	t.Run("scenario-owned namespace pre-creates the ServiceAccount", func(t *testing.T) {
		s, kubeClient := newScenario(t, "test-ns")
		s.CreateGatewayWithClass("test-ns", "gw", "istio")

		_, err := kubeClient.CoreV1().ServiceAccounts("test-ns").Get(
			t.Context(), "gw-istio", metav1.GetOptions{},
		)
		require.NoError(t, err)
	})

	t.Run("shared namespace leaves the ServiceAccount to the Gateway controller", func(t *testing.T) {
		s, kubeClient := newScenario(t)
		s.CreateGatewayWithClass("openshift-ingress", "gw", "openshift-default")

		accounts, err := kubeClient.CoreV1().ServiceAccounts("openshift-ingress").List(
			t.Context(), metav1.ListOptions{},
		)
		require.NoError(t, err)
		assert.Empty(t, accounts.Items)
	})
}
