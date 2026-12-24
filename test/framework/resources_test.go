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
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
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

func TestOnCleanupDeleteRemovesBackendResources(t *testing.T) {
	const (
		namespace = "openshift-ingress"
		name      = "root-gateway-abc123"
	)

	kubeClient := fake.NewSimpleClientset(
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}},
		&networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}},
	)
	s := &Scenario{T: t, F: &Framework{KubeClient: kubeClient}}
	s.onCleanupDelete("Deployment", namespace, name, func(ctx context.Context) error {
		return kubeClient.AppsV1().Deployments(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	})
	s.onCleanupDelete("Service", namespace, name, func(ctx context.Context) error {
		return kubeClient.CoreV1().Services(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	})
	s.onCleanupDelete("NetworkPolicy", namespace, name, func(ctx context.Context) error {
		return kubeClient.NetworkingV1().NetworkPolicies(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	})

	s.Cleanup()

	_, err := kubeClient.AppsV1().Deployments(namespace).Get(t.Context(), name, metav1.GetOptions{})
	assert.True(t, apierrors.IsNotFound(err), "Deployment should be deleted, got %v", err)
	_, err = kubeClient.CoreV1().Services(namespace).Get(t.Context(), name, metav1.GetOptions{})
	assert.True(t, apierrors.IsNotFound(err), "Service should be deleted, got %v", err)
	_, err = kubeClient.NetworkingV1().NetworkPolicies(namespace).Get(t.Context(), name, metav1.GetOptions{})
	assert.True(t, apierrors.IsNotFound(err), "NetworkPolicy should be deleted, got %v", err)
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
