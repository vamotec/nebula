#!/usr/bin/env python3
"""
USD Layer 差异计算脚本
用于计算两个 USD Layer 之间的差异
"""

import sys
import json
from typing import List, Dict, Any

try:
    from pxr import Sdf, Usd
except ImportError:
    print("ERROR: Pixar USD not installed. Please install: pip install usd-core", file=sys.stderr)
    sys.exit(1)


def compute_delta(base_path: str, modified_path: str) -> Dict[str, Any]:
    """
    计算两个 Layer 之间的差异

    Args:
        base_path: 基础 Layer 路径
        modified_path: 修改后的 Layer 路径

    Returns:
        包含变更信息的字典
    """
    # 加载 Layers
    base = Sdf.Layer.FindOrOpen(base_path)
    if not base:
        raise ValueError(f"Failed to open base layer: {base_path}")

    modified = Sdf.Layer.FindOrOpen(modified_path)
    if not modified:
        raise ValueError(f"Failed to open modified layer: {modified_path}")

    changes = []

    # 遍历 modified layer 的所有 Prims
    for prim_spec in modified.rootPrims:
        base_prim = base.GetPrimAtPath(prim_spec.path)

        # 新增的 Prim
        if not base_prim:
            changes.append({
                'prim_path': str(prim_spec.path),
                'operation': 'Add',
                'attributes': get_prim_attributes(prim_spec)
            })
            continue

        # 检查修改的属性
        for attr_spec in prim_spec.attributes:
            base_attr = base_prim.GetAttributeAtPath(attr_spec.path) if base_prim else None

            if not base_attr or (hasattr(attr_spec, 'default') and
                                hasattr(base_attr, 'default') and
                                base_attr.default != attr_spec.default):
                changes.append({
                    'prim_path': str(prim_spec.path),
                    'operation': 'Modify',
                    'attributes': {
                        attr_spec.name: str(attr_spec.default) if hasattr(attr_spec, 'default') else None
                    }
                })

    # 检查删除的 Prims
    for prim_spec in base.rootPrims:
        if not modified.GetPrimAtPath(prim_spec.path):
            changes.append({
                'prim_path': str(prim_spec.path),
                'operation': 'Remove',
                'attributes': {}
            })

    return {
        'layer_path': modified_path,
        'changes': changes,
        'timestamp': str(modified.GetFileFormatArguments().get('timestamp', '')),
    }


def get_prim_attributes(prim_spec) -> Dict[str, Any]:
    """获取 Prim 的所有属性"""
    attributes = {}
    for attr_spec in prim_spec.attributes:
        if hasattr(attr_spec, 'default'):
            attributes[attr_spec.name] = str(attr_spec.default)
    return attributes


def parse_dependencies(layer_path: str) -> List[str]:
    """
    解析 USD Layer 的依赖关系（References 和 Payloads）

    Args:
        layer_path: Layer 文件路径

    Returns:
        依赖文件路径列表
    """
    layer = Sdf.Layer.FindOrOpen(layer_path)
    if not layer:
        raise ValueError(f"Failed to open layer: {layer_path}")

    dependencies = set()

    # 遍历所有 Prims
    def traverse_prim(prim_spec):
        # 检查 References
        if hasattr(prim_spec, 'referenceList') and prim_spec.referenceList:
            for ref in prim_spec.referenceList.GetAddedOrExplicitItems():
                if hasattr(ref, 'assetPath') and ref.assetPath:
                    dependencies.add(ref.assetPath)

        # 检查 Payloads
        if hasattr(prim_spec, 'payloadList') and prim_spec.payloadList:
            for payload in prim_spec.payloadList.GetAddedOrExplicitItems():
                if hasattr(payload, 'assetPath') and payload.assetPath:
                    dependencies.add(payload.assetPath)

        # 递归子 Prims
        if hasattr(prim_spec, 'nameChildren'):
            for child in prim_spec.nameChildren:
                traverse_prim(child)

    # 遍历根 Prims
    for prim_spec in layer.rootPrims:
        traverse_prim(prim_spec)

    return list(dependencies)


def create_user_layer(layer_path: str, base_layer_path: str = None, author: str = "Unknown") -> Dict[str, Any]:
    """
    创建用户编辑 Layer

    Args:
        layer_path: 新 Layer 的保存路径
        base_layer_path: 可选的基础 Layer 路径（用于添加 sublayer）
        author: 作者名称

    Returns:
        创建结果信息
    """
    # 创建新 Layer
    layer = Sdf.Layer.CreateNew(layer_path)
    if not layer:
        raise ValueError(f"Failed to create layer: {layer_path}")

    # 设置元数据
    layer.documentation = f"User edit layer - Created by {author}"
    layer.customLayerData = {
        'author': author,
        'created_at': str(Sdf.Layer.GetCurrentFileFormatTarget())
    }

    # 如果提供了基础 Layer，添加为 sublayer
    if base_layer_path:
        layer.subLayerPaths.append(base_layer_path)

    # 保存 Layer
    layer.Save()

    return {
        'layer_path': layer_path,
        'author': author,
        'sublayers': list(layer.subLayerPaths)
    }


def apply_delta(layer_path: str, delta_json: str, create_if_missing: bool = True) -> Dict[str, Any]:
    """
    应用 Delta 到 USD Layer

    Args:
        layer_path: Layer 文件路径
        delta_json: Delta JSON 字符串
        create_if_missing: 如果 Layer 不存在是否创建

    Returns:
        应用结果信息
    """
    # 解析 Delta JSON
    delta = json.loads(delta_json)
    changes = delta.get('changes', [])

    # 打开或创建 Layer
    layer = Sdf.Layer.FindOrOpen(layer_path)
    if not layer:
        if create_if_missing:
            layer = Sdf.Layer.CreateNew(layer_path)
            if not layer:
                raise ValueError(f"Failed to create layer: {layer_path}")
        else:
            raise ValueError(f"Layer not found: {layer_path}")

    applied_count = 0
    errors = []

    # 应用每个变更
    for change in changes:
        prim_path = change.get('prim_path')
        operation = change.get('operation')
        attributes = change.get('attributes', {})

        try:
            if operation == 'Add':
                # 创建新 Prim
                prim_spec = Sdf.CreatePrimInLayer(layer, prim_path)
                if not prim_spec:
                    errors.append(f"Failed to create prim: {prim_path}")
                    continue

                # 设置属性
                for attr_name, attr_value in attributes.items():
                    attr_spec = Sdf.AttributeSpec(prim_spec, attr_name, Sdf.ValueTypeNames.Token)
                    attr_spec.default = parse_attribute_value(attr_value)

                applied_count += 1

            elif operation == 'Modify':
                # 修改现有 Prim
                prim_spec = layer.GetPrimAtPath(prim_path)
                if not prim_spec:
                    # Prim 不存在，创建它
                    prim_spec = Sdf.CreatePrimInLayer(layer, prim_path)
                    if not prim_spec:
                        errors.append(f"Failed to create prim for modify: {prim_path}")
                        continue

                # 更新属性
                for attr_name, attr_value in attributes.items():
                    attr_spec = prim_spec.attributes.get(attr_name)
                    if not attr_spec:
                        # 属性不存在，创建它
                        attr_spec = Sdf.AttributeSpec(prim_spec, attr_name, Sdf.ValueTypeNames.Token)

                    attr_spec.default = parse_attribute_value(attr_value)

                applied_count += 1

            elif operation == 'Delete' or operation == 'Remove':
                # 删除 Prim
                if layer.GetPrimAtPath(prim_path):
                    layer.RemovePrimIfInert(prim_path)
                    applied_count += 1
                else:
                    errors.append(f"Prim not found for deletion: {prim_path}")

            elif operation == 'SetMetadata':
                # 设置元数据
                prim_spec = layer.GetPrimAtPath(prim_path)
                if not prim_spec:
                    errors.append(f"Prim not found for metadata: {prim_path}")
                    continue

                for key, value in attributes.items():
                    prim_spec.SetInfo(key, parse_attribute_value(value))

                applied_count += 1
            else:
                errors.append(f"Unknown operation: {operation}")

        except Exception as e:
            errors.append(f"Error applying change to {prim_path}: {str(e)}")

    # 保存 Layer
    layer.Save()

    return {
        'layer_path': layer_path,
        'applied_count': applied_count,
        'total_changes': len(changes),
        'errors': errors,
        'success': len(errors) == 0
    }


def parse_attribute_value(value: Any) -> Any:
    """
    解析属性值，处理不同的数据类型

    Args:
        value: 输入值（可能是字符串、列表、字典等）

    Returns:
        USD 兼容的值
    """
    if isinstance(value, str):
        # 尝试解析为数字
        try:
            if '.' in value:
                return float(value)
            return int(value)
        except ValueError:
            return value

    elif isinstance(value, list):
        # 数组类型（如 Vec3f）
        return tuple(value)

    elif isinstance(value, dict):
        # 复杂类型，保持原样
        return value

    else:
        return value


def get_layer_info(layer_path: str) -> Dict[str, Any]:
    """
    获取 Layer 的详细信息

    Args:
        layer_path: Layer 文件路径

    Returns:
        Layer 信息字典
    """
    layer = Sdf.Layer.FindOrOpen(layer_path)
    if not layer:
        raise ValueError(f"Failed to open layer: {layer_path}")

    # 收集所有 Prim 路径
    prim_paths = []

    def collect_prims(prim_spec, parent_path=""):
        path = str(prim_spec.path)
        prim_paths.append(path)

        if hasattr(prim_spec, 'nameChildren'):
            for child in prim_spec.nameChildren:
                collect_prims(child, path)

    for prim_spec in layer.rootPrims:
        collect_prims(prim_spec)

    return {
        'layer_path': layer_path,
        'prim_count': len(prim_paths),
        'prim_paths': prim_paths,
        'sublayers': list(layer.subLayerPaths) if hasattr(layer, 'subLayerPaths') else [],
        'author': layer.customLayerData.get('author', 'Unknown') if hasattr(layer, 'customLayerData') else 'Unknown'
    }


def main():
    if len(sys.argv) < 2:
        print("Usage: usd_diff.py <command> [args...]", file=sys.stderr)
        print("\nCommands:", file=sys.stderr)
        print("  diff <base_layer> <modified_layer>     - Compute delta between layers", file=sys.stderr)
        print("  deps <layer>                           - Parse dependencies", file=sys.stderr)
        print("  apply-delta <layer> <delta_json>       - Apply delta to layer", file=sys.stderr)
        print("  create-layer <layer> [base_layer] [author] - Create user edit layer", file=sys.stderr)
        print("  info <layer>                           - Get layer information", file=sys.stderr)
        sys.exit(1)

    command = sys.argv[1]

    try:
        if command == "diff":
            if len(sys.argv) != 4:
                print("Usage: usd_diff.py diff <base_layer> <modified_layer>", file=sys.stderr)
                sys.exit(1)

            base_path = sys.argv[2]
            modified_path = sys.argv[3]

            delta = compute_delta(base_path, modified_path)
            print(json.dumps(delta, indent=2))

        elif command == "deps":
            if len(sys.argv) != 3:
                print("Usage: usd_diff.py deps <layer>", file=sys.stderr)
                sys.exit(1)

            layer_path = sys.argv[2]
            deps = parse_dependencies(layer_path)
            print(json.dumps(deps, indent=2))

        elif command == "apply-delta":
            if len(sys.argv) != 4:
                print("Usage: usd_diff.py apply-delta <layer> <delta_json>", file=sys.stderr)
                sys.exit(1)

            layer_path = sys.argv[2]
            delta_json = sys.argv[3]

            result = apply_delta(layer_path, delta_json)
            print(json.dumps(result, indent=2))

        elif command == "create-layer":
            if len(sys.argv) < 3:
                print("Usage: usd_diff.py create-layer <layer> [base_layer] [author]", file=sys.stderr)
                sys.exit(1)

            layer_path = sys.argv[2]
            base_layer_path = sys.argv[3] if len(sys.argv) > 3 else None
            author = sys.argv[4] if len(sys.argv) > 4 else "Unknown"

            result = create_user_layer(layer_path, base_layer_path, author)
            print(json.dumps(result, indent=2))

        elif command == "info":
            if len(sys.argv) != 3:
                print("Usage: usd_diff.py info <layer>", file=sys.stderr)
                sys.exit(1)

            layer_path = sys.argv[2]
            info = get_layer_info(layer_path)
            print(json.dumps(info, indent=2))

        else:
            print(f"Unknown command: {command}", file=sys.stderr)
            sys.exit(1)

    except Exception as e:
        print(f"ERROR: {e}", file=sys.stderr)
        import traceback
        traceback.print_exc()
        sys.exit(1)


if __name__ == '__main__':
    main()
