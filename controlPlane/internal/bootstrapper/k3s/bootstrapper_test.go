package k3s

import (
	"context"
	"io"
	"log"
	"strings"
	"testing"

	"AetherGrid/controlPlane/internal/domain"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

type fakeSSH struct {
	commands []string
	stdin    []string
}

func (f *fakeSSH) RunCommand(_ context.Context, _ string, _ int, _, _, command string) (string, error) {
	f.commands = append(f.commands, command)
	switch {
	case strings.Contains(command, "which k3s"):
		return "", nil
	case strings.Contains(command, "systemctl is-active k3s-agent"):
		return "inactive\n", nil
	case strings.Contains(command, "systemctl is-active k3s"):
		return "active\n", nil
	case strings.Contains(command, "/var/lib/rancher/k3s/server/token"):
		return "K10abc123::server:secret\n", nil
	case strings.Contains(command, "/var/lib/rancher/k3s/server/tls/server-ca.crt"):
		return "-----BEGIN CERTIFICATE-----\nTESTCERT\n-----END CERTIFICATE-----\n", nil
	case strings.Contains(command, "kubectl get nodes"):
		return "cp-node Ready control-plane\n", nil
	case strings.Contains(command, "/etc/rancher/k3s/k3s.yaml"):
		return "server: https://10.0.0.10:6443\ncertificate-authority-data: Y2EtZGF0YQ==\nclient-certificate-data: Y2VydC1kYXRh\nclient-key-data: a2V5LWRhdGE=\n", nil
	default:
		return "ok\n", nil
	}
}

func (f *fakeSSH) CopyFile(context.Context, string, int, string, string, string, string) error {
	return nil
}

func (f *fakeSSH) RunCommandStdin(_ context.Context, _ string, _ int, _, _, command string, stdin io.Reader) (string, error) {
	f.commands = append(f.commands, command)
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		f.stdin = append(f.stdin, string(b))
	}
	return "", nil
}

type fakeClusterStore struct {
	cluster *domain.Cluster
	nodes   map[string]*domain.Node
}

func (s *fakeClusterStore) GetCluster(_ context.Context, _ string) (*domain.Cluster, error) {
	return s.cluster, nil
}
func (s *fakeClusterStore) UpdateCluster(_ context.Context, c *domain.Cluster) error {
	s.cluster = c
	return nil
}
func (s *fakeClusterStore) GetNode(_ context.Context, id string) (*domain.Node, error) {
	return s.nodes[id], nil
}

func TestK3sBootstrapperFlow(t *testing.T) {
	sshExec := &fakeSSH{}
	store := &fakeClusterStore{
		cluster: &domain.Cluster{
			ID: "cluster-1",
			Spec: domain.ClusterSpec{
				Name:             "edge-k3s",
				ControlPlaneNode: "cp-1",
				WorkerNodes:      []string{"w-1"},
			},
			Status: domain.ClusterStatus{
				APIEndpoint: "10.0.0.10",
			},
		},
		nodes: map[string]*domain.Node{
			"cp-1": {ID: "cp-1", Name: "cp-node", IPAddress: "10.0.0.10"},
			"w-1":  {ID: "w-1", Name: "worker-1", IPAddress: "10.0.0.11"},
		},
	}

	cs := fake.NewSimpleClientset(&corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:   "cp-node",
			Labels: map[string]string{"node-role.kubernetes.io/control-plane": "true"},
		},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{
				{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
			},
		},
	})

	metrics := &Metrics{}
	bs := NewK3sBootstrapper(
		sshExec,
		func(string) (kubernetes.Interface, error) { return cs, nil },
		store,
		metrics,
		log.New(io.Discard, "", 0),
	)

	ctx := context.Background()
	res, err := bs.InstallServer(ctx, "cluster-1", "cp-1")
	if err != nil || !res.Succeeded {
		t.Fatalf("InstallServer: res=%+v err=%v", res, err)
	}

	joinInfo, err := bs.InitializeServer(ctx, "cluster-1", "cp-1")
	if err != nil || joinInfo.TokenHash == "" {
		t.Fatalf("InitializeServer: joinInfo=%+v err=%v", joinInfo, err)
	}

	res, err = bs.InstallAgent(ctx, "cluster-1", "w-1")
	if err != nil || !res.Succeeded {
		t.Fatalf("InstallAgent: res=%+v err=%v", res, err)
	}

	res, err = bs.JoinWorker(ctx, "cluster-1", "w-1", joinInfo)
	if err != nil || !res.Succeeded {
		t.Fatalf("JoinWorker: res=%+v err=%v", res, err)
	}
	if len(sshExec.stdin) == 0 {
		t.Fatal("expected join token to be streamed via stdin")
	}

	status, err := bs.GetClusterStatus(ctx, "cluster-1")
	if err != nil || !status.APIReachable || !status.APIHealth {
		t.Fatalf("GetClusterStatus: status=%+v err=%v", status, err)
	}
	if metrics.InstallServerCount != 1 || metrics.JoinWorkerCount != 1 {
		t.Fatalf("unexpected metrics: %+v", metrics)
	}

	// Default k8sFactory is populated when nil is passed.
	bsDefault := NewK3sBootstrapper(sshExec, nil, store, nil, log.New(io.Discard, "", 0))
	if bsDefault.k8sFactory == nil {
		t.Fatal("expected default k8sFactory when nil is passed")
	}
}
