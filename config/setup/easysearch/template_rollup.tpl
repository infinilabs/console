DELETE /_rollup/jobs/rollup_index_stats
PUT /_rollup/jobs/rollup_index_stats
{
  "rollup": {
    "source_index": "$[[SETUP_INDEX_PREFIX]]metrics",
    "target_index": "rollup_index_stats_{{ctx.source_index}}",
    "timestamp": "timestamp",
    "continuous": true,
    "page_size": 600,
    "cron": "*/5 0-23 * * *",
    "timezone": "UTC",
    "stats": [
          {
            "max": {}
          },
          {
            "min": {}
          },
          {
            "value_count": {}
          }
        ],
    "interval": "1m",
    "identity": [
      "metadata.labels.cluster_id",
      "metadata.labels.cluster_uuid",
      "metadata.labels.index_id",
      "metadata.labels.index_name",
      "metadata.category",
      "payload.elasticsearch.index_stats.index_info.health"
    ],
    "attributes": [
      "agent.*",
      "metadata.*"
    ],
    "metrics": [
      "payload.elasticsearch.index_stats.*"
    ],
    "filter": {
      "metadata.name": "index_stats"
    },
    "field_abbr": true
  }
}

DELETE /_rollup/jobs/rollup_index_health
PUT /_rollup/jobs/rollup_index_health
{
  "rollup": {
    "source_index": "$[[SETUP_INDEX_PREFIX]]metrics",
    "target_index": "rollup_index_health_{{ctx.source_index}}",
    "timestamp": "timestamp",
    "continuous": true,
    "page_size": 600,
    "cron": "*/5 0-23 * * *",
    "timezone": "UTC",
    "stats": [
          {
            "max": {}
          },
          {
            "value_count": {}
          }
        ],
    "interval": "1m",
    "identity": [
      "metadata.labels.cluster_id",
      "metadata.labels.cluster_uuid",
      "metadata.labels.index_name",
      "metadata.category",
      "payload.elasticsearch.index_health.status"
    ],
    "attributes": [
      "agent.*",
      "metadata.*"
    ],
    "metrics": [
      "payload.elasticsearch.index_health.*"
    ],
    "filter": {
      "metadata.name": "index_health"
    },
    "field_abbr": true
  }
}

DELETE /_rollup/jobs/rollup_cluster_stats
PUT /_rollup/jobs/rollup_cluster_stats
{
  "rollup": {
    "source_index": "$[[SETUP_INDEX_PREFIX]]metrics",
    "target_index": "rollup_cluster_stats_{{ctx.source_index}}",
    "page_size": 600,
    "continuous": true,
    "cron": "*/5 0-23 * * *",
    "timezone": "UTC",
    "stats": [
      {
        "max": {}
      },
      {
        "value_count": {}
      }
    ],
    "timestamp": "timestamp",
    "interval": "1m",
    "identity": [
      "metadata.labels.cluster_id",
      "metadata.labels.cluster_uuid",
      "metadata.category",
      "payload.elasticsearch.cluster_stats.status"
    ],
    "attributes": [
      "agent.*",
      "metadata.*"
    ],
    "metrics": [
      "payload.elasticsearch.cluster_stats.indices.*",
      "payload.elasticsearch.cluster_stats.nodes.*"
    ],
    "filter": {
      "metadata.name": "cluster_stats"
    },
    "field_abbr": true
  }
}

DELETE /_rollup/jobs/rollup_cluster_health
PUT /_rollup/jobs/rollup_cluster_health
{
  "rollup": {
    "source_index": "$[[SETUP_INDEX_PREFIX]]metrics",
    "target_index": "rollup_cluster_health_{{ctx.source_index}}",
    "continuous": true,
    "page_size": 600,
    "cron": "*/5 0-23 * * *",
    "timezone": "UTC",
    "stats": [
      {
        "max": {}
      },
      {
        "value_count": {}
      }
    ],
    "timestamp": "timestamp",
    "interval": "1m",
    "identity": [
      "metadata.labels.cluster_id",
      "metadata.labels.cluster_uuid",
      "metadata.category",
      "payload.elasticsearch.cluster_health.status"
    ],
    "attributes": [
      "agent.*",
      "metadata.*"
    ],
    "filter": {
      "metadata.name": "cluster_health"
    },
    "metrics": [
      "payload.elasticsearch.cluster_health.*"
    ],
    "field_abbr": true
  }
}

DELETE /_rollup/jobs/rollup_node_stats
PUT /_rollup/jobs/rollup_node_stats
{
  "rollup": {
    "source_index": "$[[SETUP_INDEX_PREFIX]]metrics",
    "target_index": "rollup_node_stats_{{ctx.source_index}}",
    "timestamp": "timestamp",
    "continuous": true,
    "page_size": 600,
    "cron": "*/5 0-23 * * *",
    "timezone": "UTC",
    "stats": [
      {
        "max": {}
      },
      {
        "min": {}
      },
      {
        "value_count": {}
      }
    ],
    "special_metrics": [
      {
        "source_field": "payload.elasticsearch.node_stats.process.cpu.percent",
        "metrics": [
          {
            "avg": {}
          },
          {
            "max": {}
          },
          {
            "min": {}
          },
          {
            "percentiles": {}
          }
        ]
      },
      {
        "source_field": "payload.elasticsearch.node_stats.jvm.mem.heap_used_in_bytes",
        "metrics": [
          {
            "avg": {}
          },
          {
            "max": {}
          },
          {
            "min": {}
          },
          {
            "percentiles": {}
          }
        ]
      }
    ],
    "interval": "1m",
    "identity": [
      "metadata.labels.cluster_id",
      "metadata.labels.cluster_uuid",
      "metadata.category",
      "metadata.labels.node_id",
      "metadata.labels.transport_address"
    ],
    "attributes": [
      "agent.*",
      "metadata.*"
    ],
    "filter": {
      "metadata.name": "node_stats"
    },
    "exclude": [
      "payload.elasticsearch.node_stats.http.routes.*"
    ],
    "metrics": [
      "payload.elasticsearch.node_stats.*"
    ],
    "field_abbr": true
  }
}

DELETE /_rollup/jobs/rollup_shard_stats_metrics
PUT /_rollup/jobs/rollup_shard_stats_metrics
{
  "rollup": {
    "source_index": "$[[SETUP_INDEX_PREFIX]]metrics",
    "target_index": "rollup_shard_stats_metrics_{{ctx.source_index}}",
    "timestamp": "timestamp",
    "continuous": true,
    "page_size": 600,
    "cron": "*/5 0-23 * * *",
    "timezone": "UTC",
    "stats": [
          {
            "max": {}
          },
          {
            "min": {}
          },
          {
            "value_count": {}
          }
        ],
    "interval": "1m",
    "identity": [
      "metadata.labels.cluster_id",
      "metadata.labels.cluster_uuid",
      "metadata.labels.index_id",
      "metadata.labels.index_name",
      "metadata.category",
      "metadata.labels.shard_id"
    ],
    "attributes": [
      "agent.*",
      "metadata.*"
    ],
    "metrics": [
      "payload.elasticsearch.shard_stats.*"
    ],
    "filter": {
      "metadata.name": "shard_stats",
      "payload.elasticsearch.shard_stats.routing.primary": true
    },
    "field_abbr": true
  }
}

DELETE /_rollup/jobs/rollup_shard_stats_state
PUT /_rollup/jobs/rollup_shard_stats_state
{
  "rollup": {
    "source_index": "$[[SETUP_INDEX_PREFIX]]metrics",
    "target_index": "rollup_shard_stats_state_{{ctx.source_index}}",
    "timestamp": "timestamp",
    "continuous": true,
    "page_size": 600,
    "cron": "*/5 0-23 * * *",
    "timezone": "UTC",
    "stats": [
          {
            "max": {}
          },
          {
            "value_count": {}
          }
        ],
    "interval": "1m",
    "identity": [
      "metadata.labels.cluster_id",
      "metadata.labels.cluster_uuid",
      "metadata.labels.index_name",
      "metadata.category",
      "payload.elasticsearch.shard_stats.routing.state",
      "metadata.labels.node_id"
    ],
    "attributes": [
      "agent.*",
      "metadata.*"
    ],
    "filter": {
      "metadata.name": "shard_stats"
    },
    "field_abbr": true
  }
}

# enable rollup search
PUT /_cluster/settings
{
  "persistent": {
    "rollup": {
      "search": {
        "enabled": "true"
      },
      "hours_before": "24"
    }
  }
}

# ilm settings for rollup indices
DELETE _ilm/policy/ilm_$[[SETUP_INDEX_PREFIX]]rollup-30days-retention
PUT _ilm/policy/ilm_$[[SETUP_INDEX_PREFIX]]rollup-30days-retention
{
  "policy": {
    "phases": {
      "hot": {
        "min_age": "0ms"
      },
      "delete": {
        "min_age": "$[[SETUP_ROLLUP_RETENTION]]",
        "actions": {
          "delete": {
            "timestamp_field": "timestamp.date_histogram",
            "min_data_age": "$[[SETUP_ROLLUP_RETENTION]]"
          }
        }
      }
    }
  }
}


# add ilm policy to rollup indices
PUT _template/rollup_policy_template
{
  "order": 1, 
  "index_patterns": ["rollup*"],
  "settings": {
    "index.lifecycle.name": "ilm_$[[SETUP_INDEX_PREFIX]]rollup-30days-retention"
  }
}

# ilm settings for index and shard rollup indices, defaults to the shared rollup retention
DELETE _ilm/policy/ilm_$[[SETUP_INDEX_PREFIX]]rollup-index-metrics-retention
PUT _ilm/policy/ilm_$[[SETUP_INDEX_PREFIX]]rollup-index-metrics-retention
{
  "policy": {
    "phases": {
      "hot": {
        "min_age": "0ms"
      },
      "delete": {
        "min_age": "$[[SETUP_ROLLUP_INDEX_METRICS_RETENTION]]",
        "actions": {
          "delete": {
            "timestamp_field": "timestamp.date_histogram",
            "min_data_age": "$[[SETUP_ROLLUP_INDEX_METRICS_RETENTION]]"
          }
        }
      }
    }
  }
}

PUT _template/rollup_index_metrics_policy_template
{
  "order": 2,
  "index_patterns": ["rollup_index_stats*", "rollup_shard_stats_metrics*"],
  "settings": {
    "index.lifecycle.name": "ilm_$[[SETUP_INDEX_PREFIX]]rollup-index-metrics-retention"
  }
}


# start all rollup jobs
POST /_rollup/jobs/rollup*/_start
