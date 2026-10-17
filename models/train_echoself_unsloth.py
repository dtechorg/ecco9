#!/usr/bin/env python3
"""
Fine-tune EchoSelf model using Unsloth.

This script loads the complete GPT-2 model and fine-tunes it on the
EchoSelf identity datasets using Unsloth's efficient training.
"""

import torch
from unsloth import FastLanguageModel
from trl import SFTTrainer
from transformers import TrainingArguments
from datasets import load_dataset
import json


def load_echoself_model(model_path="./echoself-complete"):
    """Load the EchoSelf model with Unsloth optimizations."""
    
    print("=== Loading EchoSelf Model ===")
    
    # Load model with Unsloth
    model, tokenizer = FastLanguageModel.from_pretrained(
        model_name=model_path,
        max_seq_length=1024,
        dtype=torch.float16,
        load_in_4bit=True,
    )
    
    print(f"Model loaded: {type(model).__name__}")
    print(f"Parameters: {sum(p.numel() for p in model.parameters()):,}")
    
    return model, tokenizer


def apply_lora_adapters(model):
    """Apply LoRA adapters for efficient fine-tuning."""
    
    print("\n=== Applying LoRA Adapters ===")
    
    model = FastLanguageModel.get_peft_model(
        model,
        r=16,
        target_modules=["c_attn", "c_proj", "c_fc"],
        lora_alpha=16,
        lora_dropout=0.1,
        bias="none",
        use_gradient_checkpointing=True,
    )
    
    print("LoRA adapters applied:")
    print(f"  Rank: 16")
    print(f"  Alpha: 16")
    print(f"  Dropout: 0.1")
    print(f"  Target modules: c_attn, c_proj, c_fc")
    
    return model


def prepare_dataset(data_path="./echoself_training_complete.jsonl"):
    """Load and prepare the training dataset."""
    
    print("\n=== Preparing Dataset ===")
    
    # Load dataset
    dataset = load_dataset('json', data_files=data_path, split='train')
    
    print(f"Dataset loaded: {len(dataset)} examples")
    
    # Show sample
    print("\nSample conversation:")
    sample = dataset[0]
    for msg in sample['conversations'][:2]:
        print(f"  {msg['from']}: {msg['value'][:100]}...")
    
    return dataset


def train_model(model, tokenizer, dataset, output_dir="./echoself-finetuned"):
    """Fine-tune the model on the EchoSelf dataset."""
    
    print("\n=== Starting Training ===")
    
    # Training arguments
    training_args = TrainingArguments(
        output_dir=output_dir,
        per_device_train_batch_size=2,
        gradient_accumulation_steps=4,
        warmup_steps=100,
        max_steps=500,
        learning_rate=2e-4,
        fp16=True,
        logging_steps=10,
        save_steps=50,
        save_total_limit=3,
        report_to="none",
    )
    
    # Create trainer
    trainer = SFTTrainer(
        model=model,
        tokenizer=tokenizer,
        train_dataset=dataset,
        dataset_text_field="conversations",
        max_seq_length=1024,
        args=training_args,
    )
    
    # Train
    print("Training started...")
    trainer.train()
    
    # Save
    print(f"\nSaving model to: {output_dir}")
    model.save_pretrained(output_dir)
    tokenizer.save_pretrained(output_dir)
    
    print("Training complete!")
    
    return model, tokenizer


def test_generation(model, tokenizer, prompt="Echo Self is"):
    """Test text generation with the fine-tuned model."""
    
    print("\n=== Testing Generation ===")
    
    inputs = tokenizer(prompt, return_tensors="pt").to(model.device)
    
    with torch.no_grad():
        outputs = model.generate(
            **inputs,
            max_length=100,
            temperature=0.7,
            top_p=0.9,
            do_sample=True,
        )
    
    generated_text = tokenizer.decode(outputs[0], skip_special_tokens=True)
    
    print(f"Prompt: {prompt}")
    print(f"Generated: {generated_text}")
    
    return generated_text


def main():
    """Main training pipeline."""
    
    print("=" * 60)
    print("EchoSelf Fine-Tuning with Unsloth")
    print("=" * 60)
    
    # Step 1: Load model
    model, tokenizer = load_echoself_model("./echoself-complete")
    
    # Step 2: Apply LoRA
    model = apply_lora_adapters(model)
    
    # Step 3: Prepare dataset
    dataset = prepare_dataset("./echoself_training_complete.jsonl")
    
    # Step 4: Train
    model, tokenizer = train_model(model, tokenizer, dataset)
    
    # Step 5: Test
    test_generation(model, tokenizer, "Deep Tree Echo is")
    test_generation(model, tokenizer, "My cognitive architecture")
    
    print("\n" + "=" * 60)
    print("Training Complete!")
    print("=" * 60)
    print(f"\nModel saved to: ./echoself-finetuned")
    print("\nTo use the model:")
    print("  from transformers import GPT2LMHeadModel, GPT2Tokenizer")
    print("  model = GPT2LMHeadModel.from_pretrained('./echoself-finetuned')")
    print("  tokenizer = GPT2Tokenizer.from_pretrained('./echoself-finetuned')")


if __name__ == '__main__':
    main()
